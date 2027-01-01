package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"tandembackup/internal/manifest"
	"tandembackup/internal/protokoll"
)

// aufgabe führt genau eine restic-Aufgabe aus und berichtet das Ergebnis.
func (a *Agent) aufgabe(ctx context.Context, art, plan, titel string, f func(*protokoll.Bericht) error) error {
	a.arbeit.Lock()
	defer a.arbeit.Unlock()
	return a.ausfuehren(ctx, art, plan, titel, f)
}

// ausfuehren erwartet, dass a.arbeit schon gehalten wird.
func (a *Agent) ausfuehren(ctx context.Context, art, plan, titel string, f func(*protokoll.Bericht) error) error {
	a.setzeLauf(Lauf{Aktiv: true, Was: titel, Beginn: time.Now().Unix()})
	defer a.setzeLauf(Lauf{})
	b := protokoll.Bericht{Art: art, Plan: plan, Start: time.Now().Unix()}
	err := f(&b)
	b.OK, b.Code, b.Ende = err == nil, codeVon(err), time.Now().Unix()
	if err != nil {
		a.notiz(false, titel+": "+protokoll.Klartext(b.Code)+" "+err.Error())
	} else {
		a.notiz(true, titel+": erfolgreich, "+b.Kennzahlen())
	}
	a.berichten(ctx, b)
	return err
}

func (a *Agent) setzeLauf(l Lauf) {
	a.mu.Lock()
	a.laeuft = l
	a.mu.Unlock()
}

func (a *Agent) anteil(f float64, details string) {
	a.mu.Lock()
	a.laeuft.Anteil, a.laeuft.Details = f, details
	a.mu.Unlock()
}

func (a *Agent) erfolgsstand() map[string]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return maps.Clone(a.erfolge)
}

// Sichern führt einen Sicherungsplan auf Wunsch aus. stand zählt seine Erfolge beim
// Klick: Wurde er fertig, während der Auftrag wartete, wäre ein zweiter Lauf doppelt.
func (a *Agent) Sichern(ctx context.Context, p Plan, stand int) {
	a.arbeit.Lock()
	defer a.arbeit.Unlock()
	if a.erfolgsstand()[p.Name] != stand {
		a.notiz(true, "Sicherung „"+p.Name+"“ lief gerade schon, kein zweiter Start.")
		return
	}
	a.sichere(ctx, p)
}

const (
	versuchAbstand = 30 * time.Minute
	// Jeder Abbruch hinterlässt Reste auf dem Node. Bei vollem Datenträger
	// versucht es der Zeitplan deshalb seltener. „Jetzt sichern“ geht immer.
	vollAbstand = 6 * time.Hour
)

// sichere erwartet, dass a.arbeit schon gehalten wird.
func (a *Agent) sichere(ctx context.Context, p Plan) {
	_ = a.ausfuehren(ctx, protokoll.Sicherung, p.Name, "Sicherung „"+p.Name+"“", func(b *protokoll.Bericht) error {
		_ = a.aendere(func(z *Zustand) { z.Versuch[p.Name] = time.Now().Unix() })
		var da protokoll.Bereit
		if err := a.ruf(ctx, http.MethodGet, "/agent/bereit", nil, &da); err != nil {
			return resticFehler{"verbindung", err.Error()}
		} else if da.Code != "" && da.Code != "platte_voll" {
			return resticFehler{da.Code, ""}
		}
		var err error
		if da.Code != "" {
			err = resticFehler{da.Code, ""}
		} else if p.Art == "proxmox" {
			err = a.sicherePVE(ctx, p, b)
		} else {
			err = a.sichereDateien(ctx, p, b)
		}
		if err == nil || codeVon(err) == "unvollstaendig" { // Snapshot ist trotzdem entstanden
			_ = a.aendere(func(z *Zustand) { z.Letzte[p.Name] = time.Now().Unix() })
			a.mu.Lock()
			if a.erfolge == nil {
				a.erfolge = map[string]int{}
			}
			a.erfolge[p.Name]++
			a.mu.Unlock()
		}
		if codeVon(err) == "platte_voll" {
			_ = a.aendere(func(z *Zustand) { z.Versuch[p.Name] = time.Now().Add(vollAbstand - versuchAbstand).Unix() })
		}
		return err
	})
}

func (a *Agent) sichereDateien(ctx context.Context, p Plan, b *protokoll.Bericht) error {
	w := waehleOrdner(p.Pfade, p.Ausschluesse)
	for _, x := range w.fehlt {
		a.notiz(false, "Pfad fehlt und wird übersprungen: "+x)
	}
	if len(w.da) == 0 {
		return resticFehler{"pfad_fehlt", "Kein Pfad vorhanden: " + strings.Join(p.Pfade, ", ")}
	}
	for _, x := range slices.Sorted(maps.Keys(w.links)) {
		a.notiz(true, x+" ist ein Link, gesichert wird auch sein Ziel "+w.links[x])
	}
	arg := append([]string{}, backupZusatz...)
	arg = append(arg, "--exclude-caches", "--exclude", a.datei("cache"))
	for _, x := range w.ausschluesse {
		arg = append(arg, "--exclude", x)
	}
	err := a.backup(ctx, b, p.Name, append(append(arg, "--"), w.da...))
	if err == nil && len(w.fehlt) > 0 {
		return resticFehler{"unvollstaendig", "Mindestens ein Pfad fehlt"}
	}
	return err
}

// maxUngelesen verhindert, dass ein Lauf ältere Einträge aus dem Protokoll verdrängt.
const maxUngelesen = 20

// backup ruft „restic backup“ auf und liest Fortschritt und Kennzahlen.
func (a *Agent) backup(ctx context.Context, b *protokoll.Bericht, plan string, arg []string) error {
	voll := append([]string{"backup", "--json", "--retry-lock", "15m", "--host", a.lies().Name, "--tag", "plan:" + strings.ReplaceAll(plan, ",", " ")}, arg...)
	ungelesen := 0
	_, err := a.restic(ctx, eigener, func(z []byte) {
		var m struct {
			Typ     string  `json:"message_type"`
			Anteil  float64 `json:"percent_done"`
			Neu     int64   `json:"data_added"`
			Gepackt int64   `json:"data_added_packed"`
			Gelesen int64   `json:"total_bytes_processed"`
			Fehler  struct{ Message string }
			Item    string
		}
		if json.Unmarshal(z, &m) != nil {
			return
		}
		switch m.Typ {
		case "status":
			a.anteil(m.Anteil, "")
		case "error":
			if ungelesen++; ungelesen <= maxUngelesen {
				a.notiz(false, "Nicht gelesen: "+m.Item+" "+m.Fehler.Message)
			}
		case "summary":
			b.Gelesen, b.Neu, b.Gepackt = b.Gelesen+m.Gelesen, b.Neu+m.Neu, b.Gepackt+m.Gepackt
		}
	}, voll...)
	if n := ungelesen - maxUngelesen; n > 0 {
		a.notiz(false, fmt.Sprintf("Weitere %d Dateien wurden nicht gelesen", n))
	}
	return err
}

// Pruefen kontrolliert die Struktur und täglich einen anderen Teil der Daten.
func (a *Agent) Pruefen(ctx context.Context) {
	_ = a.aufgabe(ctx, protokoll.Pruefung, "", "Prüfung des Repositorys", func(*protokoll.Bericht) error {
		_, err := a.restic(ctx, eigener, nil, "check", "--retry-lock", "15m", "--read-data-subset", fmt.Sprintf("%d/30", time.Now().YearDay()%30+1))
		if err != nil && codeVon(err) == "unbekannt" {
			return resticFehler{"beschaedigt", err.Error()}
		}
		return err
	})
}

// liste liest die Dateinamen eines Bereichs direkt über das REST-Protokoll.
func (a *Agent) liste(ctx context.Context, q quelle, typ string) (map[string]bool, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.proxy+"/"+string(q)+"/"+a.lies().Zugang.Repo+"/"+typ+"/", nil)
	if err != nil {
		return nil, 0, err
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, r.StatusCode, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	var l []string
	if err := json.NewDecoder(r.Body).Decode(&l); err != nil {
		return nil, 0, err
	}
	m := make(map[string]bool, len(l))
	for _, n := range l {
		m[n] = true
	}
	return m, http.StatusOK, nil
}

// auffaellig findet Snapshots, deren Datum nicht zum Eingang beim Node passt.
// Ein Angreifer könnte damit echte Sicherungen verdrängen.
func auffaellig(l []Snapshot, eingang map[string]int64, akzeptiert map[string]bool, jetzt time.Time) (out []Snapshot) {
	for _, s := range l {
		if akzeptiert[s.ID] {
			continue
		}
		t := s.Time.Unix()
		e, bekannt := eingang[s.ID]
		if t > jetzt.Unix()+600 || bekannt && (t > e+600 || t < e-7*86400) {
			out = append(out, s)
		}
	}
	return out
}

// Warten räumt auf: prüfen, Fenster öffnen, forget und prune, erneut prüfen,
// Löschliste für den Partner signieren.
func (a *Agent) Warten(ctx context.Context) {
	_ = a.aufgabe(ctx, protokoll.Wartung, "", "Aufräumen", func(*protokoll.Bericht) error { return a.warten(ctx) })
}

func (a *Agent) warten(ctx context.Context) error {
	z := a.lies()
	vorher, err := a.Snapshots(ctx, eigener)
	if err != nil {
		return err
	}
	var eingang map[string]int64
	if err := a.ruf(ctx, http.MethodGet, "/agent/snapshotzeiten", nil, &eingang); err != nil {
		return resticFehler{"verbindung", err.Error()}
	}
	if x := auffaellig(vorher, eingang, z.Akzeptiert, time.Now()); len(x) > 0 {
		var t []string
		for _, s := range x {
			t = append(t, fmt.Sprintf("%s (%s, %s)", s.ID[:8], s.Host, s.Time.Format("02.01.2006 15:04")))
		}
		return resticFehler{"auffaellige_zeit", "Betroffen: " + strings.Join(t, ", ")}
	}
	da := map[string]bool{}
	for _, s := range vorher {
		da[s.ID] = true
	}
	for id := range z.Bekannt {
		if !da[id] && !z.Akzeptiert[id] {
			return resticFehler{"snapshots_fehlen", "Es fehlt " + id[:8]}
		}
	}
	regel := []string{"--keep-within", z.Behalten, "--group-by", "host,paths"}
	weg, err := a.vergessen(ctx, append([]string{"--dry-run"}, regel...)...)
	if err != nil {
		return err
	}
	if len(weg) > 10 && len(weg)*2 > len(vorher) && !z.Akzeptiert["viele"] {
		return resticFehler{"viele_loeschungen", fmt.Sprintf("%d von %d Snapshots", len(weg), len(vorher))}
	}

	var f protokoll.Fenster
	if err := a.ruf(ctx, http.MethodPost, "/agent/wartung/beginnen", nil, &f); err != nil {
		return resticFehler{"beschaeftigt", err.Error()}
	}
	a.mu.Lock()
	a.fenster = f.Token
	a.mu.Unlock()
	ende := protokoll.WartungEnde{}
	defer func() {
		a.mu.Lock()
		a.fenster = ""
		a.mu.Unlock()
		if err := a.ruf(context.WithoutCancel(ctx), http.MethodPost, "/agent/wartung/beenden", ende, nil); err != nil {
			a.notiz(false, "Wartungsfenster schließen: "+err.Error())
		}
	}()
	// Verwaiste Sperren entfernen, aktive bleiben.
	if _, err := a.restic(ctx, eigener, nil, "unlock"); err != nil {
		return err
	}
	if weg, err = a.vergessen(ctx, regel...); err != nil {
		return err
	}
	if err := a.aendere(func(z *Zustand) {
		for _, id := range weg {
			z.Geloescht[id] = true
			delete(z.Bekannt, id)
		}
	}); err != nil {
		return err
	}
	if _, err := a.restic(ctx, eigener, nil, "prune"); err != nil {
		return err
	}
	// Erst wenn alles Verbliebene vollständig ist, darf beim Partner gelöscht werden.
	if _, err := a.restic(ctx, eigener, nil, "check"); err != nil {
		return resticFehler{"beschaedigt", err.Error()}
	}
	nachher, err := a.Snapshots(ctx, eigener)
	if err != nil {
		return err
	}
	a.notiz(true, fmt.Sprintf("Aufgeräumt: %d alte Stände gelöscht, %d bleiben", len(weg), len(nachher)))
	if err := a.aendere(func(z *Zustand) {
		z.Bekannt = map[string]bool{}
		for _, s := range nachher {
			z.Bekannt[s.ID] = true
		}
		delete(z.Akzeptiert, "viele")
	}); err != nil {
		return err
	}
	ende.Liste, err = a.loeschliste(ctx)
	return err
}

func (a *Agent) vergessen(ctx context.Context, arg ...string) ([]string, error) {
	b, err := a.restic(ctx, eigener, nil, append([]string{"forget", "--json"}, arg...)...)
	if err != nil {
		return nil, err
	}
	var g []struct {
		Remove []Snapshot `json:"remove"`
	}
	if len(strings.TrimSpace(string(b))) > 0 {
		if err := json.Unmarshal(b, &g); err != nil {
			return nil, err
		}
	}
	var ids []string
	for _, x := range g {
		for _, s := range x.Remove {
			ids = append(ids, s.ID)
		}
	}
	return ids, nil
}

// loeschliste vergleicht beide Kopien und signiert, was beim Partner zu viel ist.
func (a *Agent) loeschliste(ctx context.Context) (*manifest.Signiert, error) {
	z := a.lies()
	l := manifest.Liste{Repo: z.Zugang.Repo, Nr: time.Now().UnixMilli(), Dateien: map[string][]string{}}
	n := 0
	for _, typ := range []string{"snapshots", "index", "data"} {
		dort, code, err := a.liste(ctx, partner, typ)
		if code == http.StatusNotFound || code == http.StatusBadGateway {
			return nil, nil // noch keine Kopie oder nicht erreichbar: beim nächsten Mal
		}
		if err != nil {
			return nil, err
		}
		hier, _, err := a.liste(ctx, eigener, typ)
		if err != nil {
			return nil, err
		}
		for x := range dort {
			if hier[x] {
				continue
			}
			// Ein übernommener Node könnte Snapshots verschweigen, um sie löschen zu lassen.
			if typ == "snapshots" && !z.Geloescht[x] {
				return nil, resticFehler{"snapshots_fehlen", "Beim Partner liegt " + x[:8] + ", auf dem eigenen Node fehlt es"}
			}
			l.Dateien[typ] = append(l.Dateien[typ], x)
			n++
		}
	}
	if n == 0 {
		return nil, nil
	}
	s, err := manifest.Signieren(l, ed25519.PrivateKey(z.SignKey))
	return &s, err
}

// TestRestore holt zufällige Dateien aus der Kopie beim Partner und vergleicht
// sie mit der Kopie auf dem eigenen Node.
func (a *Agent) TestRestore(ctx context.Context) {
	_ = a.aufgabe(ctx, protokoll.TestRestore, "", "Test-Wiederherstellung vom Partner", func(b *protokoll.Bericht) error {
		l, err := a.Snapshots(ctx, partner)
		if err != nil {
			return resticFehler{"partner_fehlt", err.Error()}
		}
		if len(l) == 0 {
			return resticFehler{"partner_fehlt", "Beim Partner liegt noch keine Sicherung"}
		}
		s := l[rand.IntN(len(l))] //nolint:gosec // Stichprobe, kein Geheimnis
		type datei struct {
			Path string
			Size int64
			Type string
		}
		var probe []datei
		n := 0
		if _, err := a.restic(ctx, partner, func(z []byte) {
			var d datei
			if json.Unmarshal(z, &d) != nil || d.Type != "file" || d.Size > 100<<20 {
				return
			}
			if n++; len(probe) < 5 {
				probe = append(probe, d)
			} else if i := rand.IntN(n); i < 5 { //nolint:gosec // Stichprobe
				probe[i] = d
			}
		}, "ls", "--json", "--no-lock", s.ID); err != nil {
			return err
		}
		for _, d := range probe {
			h1, n1, err := a.summe(ctx, partner, s.ID, d.Path)
			if err != nil {
				return resticFehler{"abweichung", d.Path + ": " + err.Error()}
			}
			h2, _, err := a.summe(ctx, eigener, s.ID, d.Path)
			if err != nil {
				return err
			}
			if h1 != h2 || n1 != d.Size {
				return resticFehler{"abweichung", d.Path}
			}
			b.Gelesen += n1
		}
		a.notiz(true, fmt.Sprintf("%d Dateien aus der Kopie beim Partner geprüft (Snapshot %s)", len(probe), s.ID[:8]))
		return nil
	})
}

func (a *Agent) summe(ctx context.Context, q quelle, snap, pfad string) (string, int64, error) {
	c := a.befehl(ctx, q, "dump", "--no-lock", snap, pfad)
	var fehl grenzPuffer
	c.Stderr = &fehl
	p, err := c.StdoutPipe()
	if err != nil {
		return "", 0, err
	}
	if err := c.Start(); err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(h, p)
	if err := errors.Join(err, a.deute(c.Wait(), &fehl)); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
