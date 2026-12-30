package knoten

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"tandembackup/internal/db"
	"tandembackup/internal/lager"
	"tandembackup/internal/manifest"
	"tandembackup/internal/netzapi"
)

const (
	statusPort   = netzapi.StatusPort
	fensterDauer = 6 * time.Hour
)

// fensterOeffnen gibt dem Verwaltungsgerät für kurze Zeit Löschrechte.
// Vorher wird der Stand des Repositorys festgehalten.
func (k *Knoten) fensterOeffnen(ctx context.Context, g db.Geraet) (string, error) {
	t := k.tor(db.Eigene, g.Repo)
	t.mu.Lock() // wartet auf laufende Uploads, hält neue auf
	defer t.mu.Unlock()
	if t.offen() && t.geraet != g.ID || !t.offen() && k.fensterBis.Load() > time.Now().Unix() {
		return "", errors.New("Es läuft bereits eine Wartung")
	}
	k.schliesse(t)
	k.fensterBis.Store(time.Now().Add(fensterDauer).Unix())
	klappt := false
	defer func() {
		if !klappt {
			k.fensterBis.Store(0)
		}
	}()
	if n := aktiveSperren(k.L.Repo(db.Eigene, g.Repo), time.Now()); n > 0 {
		return "", errors.New("Es läuft gerade eine Sicherung, die Wartung wird später nachgeholt")
	}
	if err := k.L.Festhalten(db.Eigene, g.Repo, time.Now()); err != nil {
		return "", err
	}
	if err := k.L.Ausmisten(k.E().RueckfallTage, time.Now()); err != nil {
		return "", err
	}
	token := zufall()
	// Der Prozess mit Löschrechten läuft nur, solange das Fenster offen ist.
	sctx, ab := context.WithTimeout(context.WithoutCancel(ctx), fensterDauer)
	go func() { _ = k.schreiben.lauf(sctx) }()
	if !k.schreiben.bereit(ctx) {
		ab()
		return "", errors.New("rest-server für die Wartung startet nicht")
	}
	t.token, t.geraet, t.ablauf, t.schliess = hash(token), g.ID, time.Now().Add(fensterDauer), ab
	klappt = true
	k.ereignis("info", "wartung", "Wartung von „"+g.Name+"“ begonnen")
	return token, nil
}

func (k *Knoten) schliesse(t *tor) {
	if t.schliess != nil {
		t.schliess()
		k.fensterBis.Store(0)
	}
	t.token, t.geraet, t.schliess = "", "", nil
}

func (k *Knoten) fensterSchliessen(g db.Geraet, liste *manifest.Signiert) error {
	t := k.tor(db.Eigene, g.Repo)
	t.mu.Lock()
	if t.geraet != g.ID {
		t.mu.Unlock()
		return errors.New("kein offenes Wartungsfenster")
	}
	k.schliesse(t)
	k.nachmessen(db.Eigene, g.Repo)
	t.mu.Unlock()
	defer weck(k.weck)
	if liste == nil {
		return nil
	}
	b, err := json.Marshal(liste)
	if err != nil {
		return err
	}
	// Eine neue Liste enthält alles, was beim Partner noch zu viel ist.
	if _, err := k.DB.Exec("DELETE FROM listen WHERE repo=?", "aus-"+g.Repo); err != nil {
		return err
	}
	_, err = k.DB.Exec("INSERT INTO listen(repo,daten) VALUES(?,?)", "aus-"+g.Repo, b)
	k.ereignis("info", "wartung", "Wartung von „"+g.Name+"“ abgeschlossen")
	return err
}

// gastSchluessel merkt sich den Löschschlüssel des Partners. Er wirkt erst, wenn
// der Admin den Prüfcode am Telefon verglichen und bestätigt hat.
func (k *Knoten) gastSchluessel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Schluessel string `json:"schluessel"`
	}
	id := r.PathValue("repo")
	repo, err := k.DB.Repo(r.Context(), db.Gast, id)
	if err != nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil || len(in.Schluessel) != 44 {
		fehler(w, http.StatusBadRequest, "ungültig")
		return
	}
	if repo.Schluessel == in.Schluessel {
		return
	}
	if _, err := k.DB.Exec("UPDATE repos SET schluessel=?, bestaetigt=0 WHERE id=? AND art='gast'", in.Schluessel, id); err != nil {
		fehler(w, http.StatusInternalServerError, "Fehler")
		return
	}
	k.ereignis("warnung", "schluessel", "Der Partner hat ein neues Verwaltungsgerät. Bitte Prüfcode "+manifest.Pruefcode(in.Schluessel)+" am Telefon vergleichen und unter „Partner“ bestätigen.")
}

// gastLoeschliste nimmt eine signierte Liste an. Gelöscht wird erst im eigenen
// Wartungsfenster.
func (k *Knoten) gastLoeschliste(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("repo")
	repo, err := k.DB.Repo(r.Context(), db.Gast, id)
	if err != nil {
		fehler(w, http.StatusNotFound, "unbekannt")
		return
	}
	if !repo.Bestaetigt {
		fehler(w, http.StatusForbidden, "Der Schlüssel des Verwaltungsgeräts ist noch nicht bestätigt")
		return
	}
	var s manifest.Signiert
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<20)).Decode(&s) != nil {
		fehler(w, http.StatusBadRequest, "ungültig")
		return
	}
	if _, err := s.Pruefen(repo.Schluessel, id, repo.ListeNr); err != nil {
		k.ereignis("fehler", "loeschliste", "Löschliste des Partners abgelehnt: "+err.Error())
		fehler(w, http.StatusForbidden, err.Error())
		return
	}
	b, _ := json.Marshal(s)
	if _, err := k.DB.Exec("DELETE FROM listen WHERE repo=?", "ein-"+id); err == nil {
		_, err = k.DB.Exec("INSERT INTO listen(repo,daten) VALUES(?,?)", "ein-"+id, b)
		if err != nil {
			fehler(w, http.StatusInternalServerError, "Fehler")
		}
	}
}

// GastAufraeumen führt angenommene Löschlisten aus.
func (k *Knoten) GastAufraeumen(ctx context.Context) error {
	repos, err := k.DB.Repos(ctx, db.Gast)
	if err != nil {
		return err
	}
	for _, r := range repos {
		var b []byte
		if k.DB.QueryRowContext(ctx, "SELECT daten FROM listen WHERE repo=?", "ein-"+r.ID).Scan(&b) != nil {
			continue
		}
		var s manifest.Signiert
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		l, err := s.Pruefen(r.Schluessel, r.ID, r.ListeNr)
		if err != nil || !r.Bestaetigt {
			_, _ = k.DB.Exec("DELETE FROM listen WHERE repo=?", "ein-"+r.ID)
			continue
		}
		if err := k.loescheGast(r, l); err != nil {
			return err
		}
		if _, err := k.DB.Exec("DELETE FROM listen WHERE repo=?", "ein-"+r.ID); err != nil {
			return err
		}
	}
	return k.L.Ausmisten(k.E().RueckfallTage, time.Now())
}

func (k *Knoten) loescheGast(r db.Repo, l manifest.Liste) error {
	t := k.tor(db.Gast, r.ID)
	t.mu.Lock()
	defer t.mu.Unlock()
	ordner := k.L.Repo(db.Gast, r.ID)
	if err := k.L.Festhalten(db.Gast, r.ID, time.Now()); err != nil {
		return err
	}
	if _, err := k.DB.Exec("UPDATE repos SET liste_nr=? WHERE id=? AND art='gast'", l.Nr, r.ID); err != nil {
		return err
	}
	var n int64
	for _, typ := range []string{"snapshots", "index", "data"} { // erst Verweise, dann Daten
		for _, name := range l.Dateien[typ] {
			p := lager.Pfad(ordner, typ, name)
			if i, err := os.Stat(p); err == nil {
				n += i.Size()
			}
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if err := lager.SyncOrdner(filepath.Join(ordner, typ)); err != nil {
			return err
		}
	}
	k.nachmessen(db.Gast, r.ID)
	k.ereignis("info", "wartung", fmt.Sprintf("Kopie des Partners aufgeräumt, %d MB freigegeben. Der alte Stand bleibt %d Tage erhalten.", n/1e6, k.E().RueckfallTage))
	return nil
}

// nachmessen gleicht die mitgezählte Belegung mit dem Datenträger ab.
func (k *Knoten) nachmessen(art, id string) {
	var n int64
	for _, typ := range lager.Typen {
		l, err := lager.Liste(k.L.Repo(art, id), typ)
		if err != nil {
			return
		}
		for _, g := range l {
			n += g
		}
	}
	_, _ = k.DB.Exec("UPDATE repos SET bytes=? WHERE id=? AND art=?", n, id, art)
}
