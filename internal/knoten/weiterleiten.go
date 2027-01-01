package knoten

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tandembackup/internal/db"
	"tandembackup/internal/lager"
)

var errWartung = errors.New("Wartung läuft, die Weiterleitung wird danach fortgesetzt")

func (k *Knoten) schleifeWeiterleiten(ctx context.Context) {
	var m meldung
	for {
		if k.E().Gekoppelt() && k.L.Bereit() == nil {
			l, err := k.DB.Repos(ctx, db.Eigene)
			if err == nil {
				for _, r := range l {
					if e := k.Weiterleiten(ctx, r); e != nil {
						err = errors.Join(err, e)
					}
					k.fortschritt.Delete(r.ID)
				}
			}
			if err != nil {
				m.zeige("Weiterleitung unterbrochen: " + err.Error())
			} else {
				m.zeige("")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-k.weck:
		case <-time.After(time.Minute):
		}
	}
}

func (k *Knoten) partnerListe(ctx context.Context, id, typ string) (map[string]int64, error) {
	r, err := k.rufPartner(ctx, http.MethodGet, "/v1/gast/"+id+"/"+typ+"/", nil, 0, "Accept", "application/vnd.x.restic.rest.v2")
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Auflisten beim Partner: HTTP %d", r.StatusCode)
	}
	var l []struct {
		Name string
		Size int64
	}
	if err := json.NewDecoder(r.Body).Decode(&l); err != nil {
		return nil, err
	}
	m := make(map[string]int64, len(l))
	for _, x := range l {
		m[x.Name] = x.Size
	}
	return m, nil
}

func (k *Knoten) sende(ctx context.Context, methode, pfad string, body io.Reader, n int64) error {
	r, err := k.rufPartner(ctx, methode, pfad, body, n)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	t, _ := io.ReadAll(io.LimitReader(r.Body, 500))
	switch r.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusInsufficientStorage:
		text := "Beim Partner ist kein Platz mehr: " + strings.TrimSpace(string(t))
		k.ereignis("fehler", "kontingent", text)
		return errors.New(text)
	}
	return fmt.Errorf("Partner meldet HTTP %d: %s", r.StatusCode, strings.TrimSpace(string(t)))
}

// Weiterleiten bringt ein eigenes Repository auf den Stand des Partners. Zu
// jedem Zeitpunkt ist die Kopie dort konsistent.
func (k *Knoten) Weiterleiten(ctx context.Context, r db.Repo) error {
	ordner := k.L.Repo(db.Eigene, r.ID)
	cfg, err := os.ReadFile(filepath.Join(ordner, "config"))
	if errors.Is(err, os.ErrNotExist) {
		return nil // Repository noch nicht angelegt
	} else if err != nil {
		return err
	}
	t := k.tor(db.Eigene, r.ID)
	frei := func() error {
		t.mu.RLock()
		defer t.mu.RUnlock()
		if t.offen() {
			return errWartung
		}
		return ctx.Err()
	}
	if err := frei(); err != nil {
		return err
	}
	// Auflisten gegen die Schreibreihenfolge von restic: Alles, worauf ein
	// gelisteter Snapshot verweist, steht so sicher in den späteren Listen.
	eigene := map[string]map[string]int64{}
	for _, typ := range []string{"snapshots", "index", "data", "keys"} {
		if eigene[typ], err = lager.Liste(ordner, typ); err != nil {
			return err
		}
	}
	basis := "/v1/gast/" + r.ID + "/"
	if err := k.configAbgleich(ctx, r, basis, cfg); err != nil {
		return err
	}
	if r.Schluessel != "" {
		b, _ := json.Marshal(map[string]string{"schluessel": r.Schluessel})
		if err := k.sende(ctx, http.MethodPut, basis+"schluessel", bytes.NewReader(b), int64(len(b))); err != nil {
			return err
		}
	}
	fehlt := map[string][]string{}
	f := Fortschritt{Repo: r.ID, Beginn: time.Now().Unix()}
	for _, typ := range lager.Typen {
		dort, err := k.partnerListe(ctx, r.ID, typ)
		if err != nil {
			return err
		}
		for n, g := range eigene[typ] {
			if _, da := dort[n]; !da {
				fehlt[typ] = append(fehlt[typ], n)
				f.Gesamt += g
			}
		}
		slices.Sort(fehlt[typ])
	}
	if err := k.verloren(r.ID, fehlt["snapshots"]); err != nil {
		return err
	}
	if len(fehlt["index"])+len(fehlt["snapshots"]) == 0 {
		fehlt["data"] = slices.DeleteFunc(fehlt["data"], func(n string) bool {
			rest := ohneIndex(ordner, n, eigene["index"], time.Now())
			if rest {
				f.Gesamt -= eigene["data"][n]
			}
			return rest
		})
	}
	_, _ = k.DB.Exec("UPDATE repos SET rueckstand=? WHERE id=? AND art='eigene'", f.Gesamt, r.ID)
	for _, typ := range lager.Typen {
		for _, n := range fehlt[typ] {
			if err := frei(); err != nil {
				return err
			}
			pfad := lager.Pfad(ordner, typ, n)
			ok, err := lager.Pruefsumme(pfad)
			if err != nil {
				return err
			}
			if !ok {
				// Nichts Späteres senden, was auf diese Datei verweisen könnte.
				k.ereignis("fehler", "integritaet", "Eine Repository-Datei auf dem eigenen Node ist beschädigt. Sie wird nicht weitergegeben. Beim Partner gibt es davon noch keine Kopie; bitte Datenträger prüfen und eine neue Sicherung starten.")
				return fmt.Errorf("beschädigte Datei %s/%s", typ, n[:8])
			}
			if err := k.sendeDatei(ctx, basis+typ+"/"+n, pfad, eigene[typ][n]); err != nil {
				return err
			}
			f.Fertig += eigene[typ][n]
			if s := time.Now().Unix() - f.Beginn; s > 0 && f.Fertig > 0 {
				f.Restsek = (f.Gesamt - f.Fertig) * s / f.Fertig
			}
			k.fortschritt.Store(r.ID, f)
		}
		if len(fehlt[typ]) > 0 && typ == "data" {
			_, _ = k.DB.Exec("UPDATE repos SET rueckstand=? WHERE id=? AND art='eigene'", f.Gesamt-f.Fertig, r.ID)
		}
	}
	if err := k.gespiegelt(r.ID, eigene["snapshots"]); err != nil {
		return err
	}
	if n := len(fehlt["snapshots"]); n > 0 {
		k.vermerk("info", "weiterleitung", fmt.Sprintf("Kopie beim Partner aktualisiert, neue Stände: %d", n))
	}
	return k.listeSenden(ctx, r.ID, basis)
}

// ohneIndex erkennt Daten, auf die noch kein Index verweisen kann, weil sie jünger
// sind als alle: Die Sicherung läuft noch oder wurde abgebrochen. Sie warten, damit
// Reste nicht auch beim Partner Platz belegen. Nur aufschieben, nie auslassen:
// Eine verstellte Uhr darf keine Lücke in der Kopie hinterlassen.
func ohneIndex(ordner, name string, index map[string]int64, jetzt time.Time) bool {
	i, err := os.Stat(lager.Pfad(ordner, "data", name))
	if err != nil || jetzt.Sub(i.ModTime()) > 24*time.Hour || i.ModTime().After(jetzt.Add(time.Minute)) {
		return false
	}
	for n := range index {
		x, err := os.Stat(lager.Pfad(ordner, "index", n))
		if err != nil || !i.ModTime().After(x.ModTime()) {
			return false
		}
	}
	return true
}

// verloren nimmt Stände zurück, die schon beim Partner lagen und dort jetzt fehlen,
// z. B. nach einem Wechsel seiner Platte. Sonst zeigte die Oberfläche eine Kopie
// an, die es nicht gibt. gespiegelt setzt sie nach der Übertragung wieder.
func (k *Knoten) verloren(id string, fehlt []string) error {
	tx, err := k.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var n int64
	for _, s := range fehlt {
		r, err := tx.Exec("UPDATE snapshots SET partner=0 WHERE id=? AND partner=1", s)
		if err != nil {
			return err
		}
		x, _ := r.RowsAffected()
		n += x
	}
	if n == 0 {
		return nil
	}
	if _, err := tx.Exec("UPDATE geraete SET beim_partner=COALESCE((SELECT MAX(zeit) FROM snapshots WHERE geraet=geraete.id AND partner=1),0) WHERE repo=? AND beim_partner>0", id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	k.ereignis("warnung", "weiterleitung", fmt.Sprintf("Beim Partner fehlen %d Stände, die dort schon lagen. Sie werden neu übertragen. Hat er seinen Datenträger nicht gewechselt, sollte er ihn prüfen.", n))
	return nil
}

func (k *Knoten) gespiegelt(id string, snaps map[string]int64) error {
	tx, err := k.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for s := range snaps {
		if _, err := tx.Exec("UPDATE snapshots SET partner=1 WHERE id=? AND partner=0", s); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("UPDATE geraete SET beim_partner=COALESCE((SELECT MAX(zeit) FROM snapshots WHERE geraet=geraete.id AND partner=1),beim_partner) WHERE repo=?", id); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE repos SET rueckstand=0, gespiegelt=? WHERE id=? AND art='eigene'", time.Now().Unix(), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (k *Knoten) configAbgleich(ctx context.Context, r db.Repo, basis string, eigene []byte) error {
	resp, err := k.rufPartner(ctx, http.MethodGet, basis+"config", nil, 0)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	dort, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		if r.ConfigHash != "" {
			if h, err := k.configSichern(db.Eigene, r.ID); err != nil || h != r.ConfigHash {
				return errors.New("Die Datei config ist beschädigt und wird nicht weitergegeben")
			}
		}
		if err := k.sende(ctx, http.MethodPost, basis+"?create=true", nil, 0); err != nil {
			return err
		}
		return k.sende(ctx, http.MethodPost, basis+"config", bytes.NewReader(eigene), int64(len(eigene)))
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("Partner meldet HTTP %d", resp.StatusCode)
	case !bytes.Equal(dort, eigene):
		if r.ConfigHash == hash(string(dort)) { // eigene Kopie beschädigt, die dortige passt
			k.ereignis("warnung", "integritaet", "Die beschädigte Datei config wurde aus der Kopie beim Partner repariert.")
			return lager.Schreibe(filepath.Join(k.L.Repo(db.Eigene, r.ID), "config"), dort)
		}
		k.ereignis("fehler", "integritaet", "Die Kopie beim Partner gehört zu einem anderen Repository oder ist beschädigt.")
		return errors.New("config weicht ab")
	}
	return nil
}

func (k *Knoten) sendeDatei(ctx context.Context, ziel, pfad string, n int64) error {
	f, err := os.Open(pfad)
	if err != nil {
		return err
	}
	defer f.Close()
	err = k.sende(ctx, http.MethodPost, ziel, &drossel{ctx: ctx, r: f, k: k}, n)
	return err
}

// drossel begrenzt die Senderate nach Uhrzeit und zählt den Verkehr.
type drossel struct {
	ctx context.Context
	r   io.Reader
	k   *Knoten
}

func (d *drossel) Read(p []byte) (int, error) {
	e, h := d.k.E(), time.Now().Hour()
	rate := e.BandbreiteNacht
	if e.TagVon <= e.TagBis && h >= e.TagVon && h < e.TagBis || e.TagVon > e.TagBis && (h >= e.TagVon || h < e.TagBis) {
		rate = e.BandbreiteTag
	}
	if rate > 0 {
		p = p[:min(len(p), max(1024, rate*1024/10))]
	}
	n, err := d.r.Read(p)
	d.k.zaehler.TunnelRaus.Add(int64(n))
	if rate > 0 && n > 0 && !schlafe(d.ctx, time.Duration(n)*time.Second/time.Duration(rate*1024)) {
		return n, d.ctx.Err()
	}
	return n, err
}

// listeSenden reicht die signierte Löschliste weiter, erst nachdem alle neuen
// Dateien angekommen sind.
func (k *Knoten) listeSenden(ctx context.Context, id, basis string) error {
	var b []byte
	if k.DB.QueryRowContext(ctx, "SELECT daten FROM listen WHERE repo=?", "aus-"+id).Scan(&b) != nil {
		return nil
	}
	if p, _ := k.Peer(); !p.Bestaetigt[id] {
		k.ereignis("warnung", "schluessel", "Beim Partner wird noch nicht aufgeräumt: Er muss den Prüfcode deines Verwaltungsgeräts bestätigen.")
		return nil
	}
	if err := k.sende(ctx, http.MethodPut, basis+"loeschliste", bytes.NewReader(b), int64(len(b))); err != nil {
		return err
	}
	_, err := k.DB.Exec("DELETE FROM listen WHERE repo=?", "aus-"+id)
	return err
}
