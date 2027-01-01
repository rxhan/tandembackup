package knoten

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"

	"tandembackup/internal/adresse"
	"tandembackup/internal/config"
	"tandembackup/internal/db"
	"tandembackup/internal/lager"
	"tandembackup/internal/manifest"
	"tandembackup/internal/protokoll"
)

// AdminAPI ist die Schnittstelle der Weboberfläche. Ohne Anmeldung erreichbar
// ist sie nur über den lokalen Socket im Container.
func (k *Knoten) AdminAPI() http.Handler {
	m := http.NewServeMux()
	k.kontoAPI(m)
	auf := func(muster string, f func(r *http.Request) (any, error)) {
		m.HandleFunc(muster, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
			v, err := f(r)
			var fe felder
			switch {
			case errors.As(err, &fe):
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]any{"felder": fe})
			case err != nil:
				fehler(w, http.StatusBadRequest, err.Error())
			default:
				sendeJSON(w, v)
			}
		})
	}
	auf("GET /api/status", func(r *http.Request) (any, error) { return k.Uebersicht(r.Context()) })
	auf("GET /api/einstellungen", func(*http.Request) (any, error) {
		k.mu.RLock()
		defer k.mu.RUnlock()
		return map[string]any{"werte": k.e.Maskiert(), "fest": k.fest}, nil
	})
	auf("PATCH /api/einstellungen", func(r *http.Request) (any, error) {
		roh, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		var kaputt error
		f, err := k.Aendern(r.Context(), func(e *config.Einstellungen) {
			neu := *e
			if kaputt = json.Unmarshal(roh, &neu); kaputt == nil {
				e.Uebernehmen(&neu)
				*e = neu
			}
		})
		if kaputt != nil {
			return nil, errors.New("Ein Wert hat das falsche Format.")
		}
		if len(f) > 0 {
			return nil, felder(f)
		}
		if err == nil {
			k.ereignis("info", "einstellungen", "Einstellungen geändert")
		}
		return map[string]bool{"ok": true}, err
	})
	auf("POST /api/pruefen/{was}", k.eingabePruefen)
	auf("GET /api/speicher", func(*http.Request) (any, error) { return k.L.Untersuchen(), nil })
	auf("POST /api/speicher", func(r *http.Request) (any, error) {
		if err := k.L.Einrichten(); err != nil {
			return nil, err
		}
		// Nach einem Umzug nennt die Datenbank noch die Belegung des alten Datenträgers.
		for _, art := range []string{db.Eigene, db.Gast} {
			l, err := k.DB.Repos(r.Context(), art)
			if err != nil {
				return nil, err
			}
			for _, x := range l {
				k.nachmessen(art, x.ID)
			}
		}
		go k.belegungAbgleichen()
		return k.L.Untersuchen(), nil
	})
	auf("GET /api/geraete", func(r *http.Request) (any, error) { return k.DB.Geraete(r.Context()) })
	auf("POST /api/geraete/code", func(r *http.Request) (any, error) {
		var in struct {
			EigenesRepo bool `json:"eigenes_repo"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		c, err := k.neuerCode(in.EigenesRepo)
		return map[string]any{"code": c, "minuten": int(codeGueltig.Minutes())}, err
	})
	auf("POST /api/geraete/android", func(r *http.Request) (any, error) {
		var in struct{ Name string }
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			return nil, errors.New("Bitte einen Namen eingeben.")
		}
		if err := config.Anzeigename(in.Name); err != nil {
			return nil, err
		}
		z, err := k.geraetAnlegen(r.Context(), "", in.Name, "android")
		if err != nil {
			return nil, err
		}
		_, err = k.DB.Exec("UPDATE geraete SET eingerichtet=1 WHERE id=?", z.ID)
		adr := fmt.Sprintf("https://%s:%d/r/%s/", k.E().WebName(), k.WebPort, z.Repo)
		return map[string]string{"adresse": adr, "nutzer": z.ID, "passwort": z.Token}, err
	})
	auf("PATCH /api/geraete/{id}", func(r *http.Request) (any, error) {
		g, err := k.DB.Geraet(r.Context(), r.PathValue("id"))
		if err != nil {
			return nil, errors.New("Gerät nicht gefunden")
		}
		alt := g
		if err := json.NewDecoder(r.Body).Decode(&g); err != nil {
			return nil, errors.New("Ungültige Angaben")
		}
		if err := config.Anzeigename(g.Name); err != nil {
			return nil, err
		}
		if g.Verwaltung { // je Repository genau eines
			if g.System == "android" {
				return nil, errors.New("Ein Android-Gerät kann nicht Verwaltungsgerät sein.")
			}
			if _, err := k.DB.Exec("UPDATE geraete SET verwaltung=0 WHERE repo=(SELECT repo FROM geraete WHERE id=?)", r.PathValue("id")); err != nil {
				return nil, err
			}
		}
		_, err = k.DB.Exec("UPDATE geraete SET name=?, verwaltung=?, gesperrt=? WHERE id=?", g.Name, g.Verwaltung, g.Gesperrt, r.PathValue("id"))
		if err == nil {
			k.vermerkGeraet(alt, g)
		}
		return map[string]bool{"ok": true}, err
	})
	auf("DELETE /api/geraete/{id}", func(r *http.Request) (any, error) {
		// Nur der Zugang verschwindet. Gesicherte Daten bleiben erhalten.
		g, err := k.DB.Geraet(r.Context(), r.PathValue("id"))
		if err != nil {
			return nil, errors.New("Gerät nicht gefunden")
		}
		if _, err = k.DB.Exec("DELETE FROM geraete WHERE id=?", g.ID); err == nil {
			k.vermerk("info", "geraet", "Gerät „"+g.Name+"“ entfernt, seine Sicherungen bleiben erhalten")
		}
		return map[string]bool{"ok": true}, err
	})
	auf("POST /api/geraete/{id}/auftrag/{art}", func(r *http.Request) (any, error) {
		g, err := k.DB.Geraet(r.Context(), r.PathValue("id"))
		if err != nil {
			return nil, errors.New("Gerät nicht gefunden")
		}
		if r.PathValue("art") != "sicherung" && !g.Verwaltung {
			return nil, errors.New("Diese Aufgabe kann nur das Verwaltungsgerät ausführen.")
		}
		return map[string]bool{"ok": true}, k.beauftragen(g.ID, r.PathValue("art"))
	})
	text := func(r *http.Request) (string, error) {
		var in struct{ Text string }
		err := json.NewDecoder(r.Body).Decode(&in)
		return in.Text, err
	}
	auf("POST /api/partner/einladung", func(r *http.Request) (any, error) {
		t, err := k.Einladen(r.Context())
		return map[string]string{"text": t}, err
	})
	auf("POST /api/partner/annehmen", func(r *http.Request) (any, error) {
		t, err := text(r)
		if err != nil {
			return nil, err
		}
		a, err := k.Annehmen(r.Context(), t)
		if err == nil {
			k.vermerk("info", "partner", "Einladung des Partners angenommen")
		}
		return map[string]string{"text": a}, err
	})
	auf("POST /api/partner/abschliessen", func(r *http.Request) (any, error) {
		t, err := text(r)
		if err != nil {
			return nil, err
		}
		if err := k.Abschliessen(r.Context(), t); err != nil {
			return nil, err
		}
		k.vermerk("info", "partner", "Kopplung mit dem Partner abgeschlossen")
		return map[string]bool{"ok": true}, nil
	})
	auf("POST /api/partner/code", func(r *http.Request) (any, error) {
		return map[string]bool{"ok": true}, k.DB.SetzeWert("kopplung_ok", k.DB.Wert("kopplung_code"))
	})
	auf("POST /api/partner/schluessel/{repo}", func(r *http.Request) (any, error) {
		t, err := text(r) // der angezeigte Code, damit nie ein inzwischen getauschter Schlüssel bestätigt wird
		if err != nil {
			return nil, err
		}
		x, err := k.DB.Repo(r.Context(), db.Gast, r.PathValue("repo"))
		if err != nil || x.Schluessel == "" || manifest.Pruefcode(x.Schluessel) != t {
			return nil, errors.New("Der Schlüssel hat sich geändert. Bitte Seite neu laden und Code erneut vergleichen.")
		}
		_, err = k.DB.Exec("UPDATE repos SET bestaetigt=1 WHERE id=? AND art='gast'", x.ID)
		if err == nil {
			k.vermerk("info", "schluessel", "Verwaltungsgerät des Partners bestätigt")
		}
		return map[string]bool{"ok": true}, err
	})
	auf("POST /api/jetzt/{was}", func(r *http.Request) (any, error) {
		ctx := context.WithoutCancel(r.Context())
		switch r.PathValue("was") {
		case "pruefen":
			return map[string]bool{"ok": true}, k.AllesPruefen(ctx)
		case "aufraeumen":
			return map[string]bool{"ok": true}, k.GastAufraeumen(ctx)
		case "weiterleiten":
			weck(k.weck)
			return map[string]bool{"ok": true}, nil
		case "testnachricht":
			return map[string]bool{"ok": true}, k.benachrichtigung("info", "Das ist eine Testnachricht.")
		}
		return nil, errors.New("unbekannt")
	})
	auf("GET /api/ereignisse", func(r *http.Request) (any, error) {
		return tabelle(k.DB, "SELECT id,zeit,stufe,art,text FROM ereignisse WHERE stufe<>'info' OR ? ORDER BY id DESC LIMIT 500", r.URL.Query().Get("nur") != "warnungen")
	})
	auf("GET /api/berichte", func(r *http.Request) (any, error) {
		l, err := tabelle(k.DB, `SELECT b.id,b.geraet,COALESCE(g.name,'(entfernt)') AS name,b.art,b.plan,b.ok,b.code,b.start,b.ende,b.gelesen,b.neu,b.gepackt
			FROM berichte b LEFT JOIN geraete g ON g.id=b.geraet WHERE b.start>=? AND b.start<=? ORDER BY b.start DESC LIMIT 2000`, zeitraum(r)...)
		for _, z := range l {
			if c, _ := z["code"].(string); c != "" {
				z["text"] = protokoll.Klartext(c)
			}
		}
		return l, err
	})
	auf("GET /api/verlauf", func(r *http.Request) (any, error) {
		z := zeitraum(r)
		s, w, err := k.Verlauf(r.Context(), z[0].(int64), z[1].(int64))
		return map[string]any{"schritt": s, "reihen": w}, err
	})
	m.HandleFunc("GET /api/verlauf.csv", k.verlaufCSV)
	m.HandleFunc("GET /api/live", k.live)
	m.HandleFunc("POST /api/qr", func(w http.ResponseWriter, r *http.Request) {
		t, err := text(r)
		if err != nil {
			fehler(w, http.StatusBadRequest, "ungültig")
			return
		}
		b, err := qr.Encode(t, qr.L, qr.Auto)
		if err == nil {
			g := b.Bounds().Dx()
			b, err = barcode.Scale(b, g*4, g*4)
		}
		if err != nil {
			fehler(w, http.StatusBadRequest, "Zu lang für einen QR-Code")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_ = png.Encode(w, b)
	})
	m.HandleFunc("POST /api/konfig/export", k.konfigExport)
	return m
}

// vermerkGeraet hält fest, was sich an einem Gerät geändert hat.
func (k *Knoten) vermerkGeraet(alt, neu db.Geraet) {
	if alt.Name != neu.Name {
		k.vermerk("info", "geraet", "Gerät „"+alt.Name+"“ heißt jetzt „"+neu.Name+"“")
	}
	switch {
	case !alt.Gesperrt && neu.Gesperrt:
		k.vermerk("info", "geraet", "Gerät „"+neu.Name+"“ gesperrt")
	case alt.Gesperrt && !neu.Gesperrt:
		k.vermerk("info", "geraet", "Gerät „"+neu.Name+"“ entsperrt")
	}
	switch {
	case !alt.Verwaltung && neu.Verwaltung:
		k.vermerk("info", "geraet", "Gerät „"+neu.Name+"“ ist jetzt Verwaltungsgerät")
	case alt.Verwaltung && !neu.Verwaltung:
		k.vermerk("info", "geraet", "Gerät „"+neu.Name+"“ ist nicht mehr Verwaltungsgerät")
	}
}

type felder map[string]string

func (f felder) Error() string { return "Bitte die markierten Felder prüfen." }

func zeitraum(r *http.Request) []any {
	jetzt := time.Now().Unix()
	von, e1 := strconv.ParseInt(r.URL.Query().Get("von"), 10, 64)
	bis, e2 := strconv.ParseInt(r.URL.Query().Get("bis"), 10, 64)
	if e1 != nil {
		von = jetzt - tag
	}
	if e2 != nil {
		bis = jetzt
	}
	return []any{von, bis}
}

func tabelle(d *db.DB, sql string, arg ...any) ([]map[string]any, error) {
	r, err := d.Query(sql, arg...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	sp, err := r.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for r.Next() {
		w, z := make([]any, len(sp)), make([]any, len(sp))
		for i := range w {
			z[i] = &w[i]
		}
		if err := r.Scan(z...); err != nil {
			return nil, err
		}
		o := map[string]any{}
		for i, n := range sp {
			o[n] = w[i]
		}
		out = append(out, o)
	}
	return out, r.Err()
}

// Uebersicht ist der Inhalt des Dashboards.
func (k *Knoten) Uebersicht(ctx context.Context) (any, error) {
	e := k.E()
	g, err := k.DB.Geraete(ctx)
	if err != nil {
		return nil, err
	}
	eigene, err := k.DB.Repos(ctx, db.Eigene)
	if err != nil {
		return nil, err
	}
	gast, err := k.DB.Repos(ctx, db.Gast)
	if err != nil {
		return nil, err
	}
	n := k.Netz()
	peer, seit := k.Peer()
	lauf := []Fortschritt{}
	k.fortschritt.Range(func(_, v any) bool { lauf = append(lauf, v.(Fortschritt)); return true })
	type gastSicht struct {
		ID         string `json:"id"`
		Bytes      int64  `json:"bytes"`
		Code       string `json:"code"`
		Bestaetigt bool   `json:"bestaetigt"`
	}
	gs := []gastSicht{}
	for _, r := range gast {
		s := gastSicht{r.ID, r.Bytes, "", r.Bestaetigt}
		if r.Schluessel != "" {
			s.Code = manifest.Pruefcode(r.Schluessel)
		}
		gs = append(gs, s)
	}
	type repoSicht struct {
		db.Repo
		Code        string `json:"code"`
		TestRestore int64  `json:"testrestore"`
		Pruefung    int64  `json:"pruefung"`
		Wartung     int64  `json:"wartung"`
		Bestaetigt  bool   `json:"bestaetigt"`
	}
	rs := []repoSicht{}
	for _, r := range eigene {
		s := repoSicht{Repo: r, TestRestore: k.zahlWert("ok_testrestore_" + r.ID), Pruefung: k.zahlWert("ok_pruefung_" + r.ID), Wartung: k.zahlWert("ok_wartung_" + r.ID), Bestaetigt: peer.Bestaetigt[r.ID]}
		if r.Schluessel != "" {
			s.Code = manifest.Pruefcode(r.Schluessel)
		}
		s.Schluessel = ""
		rs = append(rs, s)
	}
	platz := k.L.Untersuchen()
	eigeneAdr := ""
	if a, _, err := adresse.Eigene(k.LanIf, n.Gegenstelle); err == nil {
		eigeneAdr = a.String()
	}
	var peerSeit int64
	if !seit.IsZero() {
		peerSeit = seit.Unix()
	}
	s := map[string]any{
		"zeit": time.Now().Unix(), "version": k.Version, "neue_version": k.neueVersion(ctx), "name": e.Name, "hostname": e.Hostname, "web_hostname": e.WebName(), "web_port": k.WebPort,
		"assistent_fertig": e.AssistentFertig, "gekoppelt": e.Gekoppelt(), "warn_stunden": e.WarnStunden,
		"geraete": g, "repos": rs, "weiterleitung": lauf, "speicher": platz, "letzte_pruefung": k.zahlWert("letzte_pruefung"),
		"partner": map[string]any{"name": e.PeerName, "hostname": e.PeerHost, "zuletzt": peerSeit, "version": peer.Version, "limit": peer.Limit, "belegt": peer.Belegt,
			"repos": gs, "code": k.DB.Wert("kopplung_code"), "code_ok": k.DB.Wert("kopplung_ok") != "" && k.DB.Wert("kopplung_ok") == k.DB.Wert("kopplung_code"),
			"gast_limit": int64(e.GastLimitGB) * 1e9, "gast_belegt": k.gastBelegt(ctx)},
		"tunnel": map[string]any{"handshake": max(0, n.Handshake.Unix()), "adresse": n.Gegenstelle, "eigene_adresse": eigeneAdr, "latenz_ms": k.latenz(ctx),
			"verworfen": n.Verworfen, "firewall_ok": n.FirewallOk, "mtu": n.MTU, "oeffentlicher_schluessel": n.PublicKey},
		"system": systemWerte(),
	}
	stufe, text := k.ampel(e, g, eigene, platz, time.Now())
	s["ampel"] = map[string]string{"stufe": stufe, "text": text}
	return s, nil
}

func (k *Knoten) latenz(ctx context.Context) int64 {
	if !k.E().Gekoppelt() {
		return -1
	}
	ctx, ab := context.WithTimeout(ctx, time.Second)
	defer ab()
	t := time.Now()
	r, err := k.rufPartner(ctx, http.MethodGet, "/v1/status", nil, 0)
	if err != nil {
		return -1
	}
	_ = r.Body.Close()
	return time.Since(t).Milliseconds()
}

// ampel fasst den Zustand in einem Satz zusammen. Der schlechteste Befund zählt.
func (k *Knoten) ampel(e config.Einstellungen, g []db.Geraet, repos []db.Repo, sp lager.Info, jetzt time.Time) (string, string) {
	if !sp.Eingerichtet {
		if e.AssistentFertig {
			return "rot", "Der Backup-Datenträger fehlt. Es werden keine Sicherungen angenommen."
		}
		return "gelb", "Die Einrichtung ist noch nicht abgeschlossen."
	}
	if sp.Voll() {
		return "rot", "Der Backup-Datenträger ist voll. Neue Sicherungen scheitern, vorhandene bleiben erhalten."
	}
	grenze := jetzt.Unix() - int64(e.WarnStunden)*3600
	var alt, neu []string
	aeltesteKopie := jetzt.Unix()
	aktiv := 0
	for _, x := range g {
		if x.Gesperrt {
			continue
		}
		aktiv++
		switch {
		case x.Gesichert == 0:
			neu = append(neu, "„"+x.Name+"“")
		case x.Gesichert < grenze:
			alt = append(alt, "„"+x.Name+"“")
		}
		aeltesteKopie = min(aeltesteKopie, x.BeimPartner)
	}
	switch {
	case aktiv == 0:
		return "gelb", "Noch kein Gerät angemeldet."
	case len(alt) > 0:
		return "rot", "Überfällig: " + strings.Join(alt, ", ") + ". Bitte prüfen, ob das Gerät läuft und im Heimnetz ist."
	case len(neu) > 0:
		return "gelb", "Noch nie gesichert: " + strings.Join(neu, ", ") + "."
	case !e.Gekoppelt():
		return "gelb", "Alles im eigenen Haus gesichert. Eine Kopie beim Partner fehlt noch."
	case aeltesteKopie == 0:
		return "gelb", "Im eigenen Haus gesichert. Die Kopie zum Partner ist noch unterwegs."
	case aeltesteKopie < grenze:
		return "rot", "Die Kopie beim Partner ist veraltet: " + vor(jetzt.Unix()-aeltesteKopie) + "."
	}
	for _, r := range repos {
		verw := slices.ContainsFunc(g, func(x db.Geraet) bool { return x.Repo == r.ID && x.Verwaltung && !x.Gesperrt })
		if !verw && r.Name == "gemeinsam" {
			return "gelb", "Alles gesichert, aber kein Verwaltungsgerät bestimmt. Alte Sicherungen werden nicht aufgeräumt und nicht geprüft."
		}
	}
	return "gruen", "Alles gesichert. Letzte Kopie beim Partner: " + vor(jetzt.Unix()-aeltesteKopie) + "."
}

func vor(s int64) string {
	switch {
	case s < 120:
		return "gerade eben"
	case s < 7200:
		return fmt.Sprintf("vor %d Minuten", s/60)
	case s < 2*tag:
		return fmt.Sprintf("vor %d Stunden", s/3600)
	}
	return fmt.Sprintf("vor %d Tagen", s/tag)
}

func systemWerte() map[string]any {
	m := map[string]any{}
	if b, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			m["temperatur"] = n / 1000
		}
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, z := range strings.Split(string(b), "\n") {
			f := strings.Fields(z)
			if len(f) >= 2 && (f[0] == "MemTotal:" || f[0] == "MemAvailable:") {
				n, _ := strconv.ParseInt(f[1], 10, 64)
				m[strings.ToLower(strings.TrimSuffix(f[0], ":"))] = n * 1024
			}
		}
	}
	return m
}

func (k *Knoten) live(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	c := http.NewResponseController(w)
	bisher, neu, ende := k.Abonnieren()
	defer ende()
	sende := func(name string, v any) bool {
		b, _ := json.Marshal(v)
		_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		return err == nil && c.Flush() == nil
	}
	if !sende("stunde", bisher) {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case p := <-neu:
			if _, ok := k.angemeldet(r); !ok && r.TLS != nil {
				return
			}
			if !sende("punkt", p) {
				return
			}
		}
	}
}

func (k *Knoten) verlaufCSV(w http.ResponseWriter, r *http.Request) {
	z := zeitraum(r)
	_, reihen, err := k.Verlauf(r.Context(), z[0].(int64), z[1].(int64))
	if err != nil {
		fehler(w, http.StatusInternalServerError, "Fehler")
		return
	}
	namen := map[string]string{}
	if l, err := k.DB.Geraete(r.Context()); err == nil {
		for _, g := range l {
			namen["g:"+g.ID] = "geraet " + g.Name
		}
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="tandembackup.csv"`)
	c := csv.NewWriter(w)
	_ = c.Write([]string{"zeit", "reihe", "wert"})
	for n, l := range reihen {
		if namen[n] != "" {
			n = namen[n]
		}
		for _, p := range l {
			_ = c.Write([]string{time.Unix(int64(p[0]), 0).Format(time.RFC3339), n, strconv.FormatFloat(p[1], 'f', 0, 64)})
		}
	}
	c.Flush()
}

// konfigExport liefert die mit einem Passwort verschlüsselte Datenbank (Format age).
func (k *Knoten) konfigExport(w http.ResponseWriter, r *http.Request) {
	var in struct{ Passwort string }
	if !liesJSON(w, r, &in) {
		return
	}
	if err := passwortOK(in.Passwort); err != nil {
		fehler(w, http.StatusBadRequest, err.Error())
		return
	}
	var b bytes.Buffer
	if err := k.konfigSichern(&b, in.Passwort); err != nil {
		fehler(w, http.StatusInternalServerError, "Export fehlgeschlagen")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="tandembackup-konfiguration.age"`)
	_, _ = w.Write(b.Bytes())
}

func (k *Knoten) konfigSichern(w io.Writer, passwort string) error {
	datei := filepath.Join(k.Ordner, "export-"+zufall()+".db")
	defer os.Remove(datei)
	if _, err := k.DB.Exec("VACUUM INTO ?", datei); err != nil {
		return err
	}
	b, err := os.ReadFile(datei)
	if err != nil {
		return err
	}
	rcp, err := age.NewScryptRecipient(passwort)
	if err != nil {
		return err
	}
	a, err := age.Encrypt(w, rcp)
	if err != nil {
		return err
	}
	_, err = a.Write(b)
	return errors.Join(err, a.Close())
}

// KonfigLaden stellt die Datenbank vor dem Start aus einer Sicherung her.
func KonfigLaden(ordner string, r io.Reader, passwort string) error {
	id, err := age.NewScryptIdentity(passwort)
	if err != nil {
		return err
	}
	a, err := age.Decrypt(r, id)
	if err != nil {
		return errors.New("Passwort falsch oder Datei beschädigt")
	}
	b, err := io.ReadAll(a)
	if err != nil {
		return err
	}
	ziel := filepath.Join(ordner, "node.db")
	if _, err := os.Stat(ziel); err == nil {
		if err := os.Rename(ziel, ziel+".vor-import-"+time.Now().Format("20060102-150405")); err != nil {
			return err
		}
	}
	for _, x := range []string{"-wal", "-shm"} {
		_ = os.Remove(ziel + x)
	}
	return lager.Schreibe(ziel, b)
}

// Web verbindet alles, was im Heimnetz erreichbar ist.
func (k *Knoten) Web(oberflaeche http.Handler) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	m.HandleFunc("GET /download/{name}", paket)
	m.HandleFunc("/r/{repo}/{rest...}", k.geraeteRepo)
	m.HandleFunc("/b/{repo}/{rest...}", k.partnerRepo)
	m.HandleFunc("POST /agent/koppeln", k.koppeln)
	m.HandleFunc("POST /agent/melden", k.melden)
	m.HandleFunc("POST /agent/bericht", k.bericht)
	m.HandleFunc("GET /agent/bereit", k.agentBereit)
	m.HandleFunc("POST /agent/wartung/{schritt}", k.agentWartung)
	m.HandleFunc("GET /agent/snapshotzeiten", k.snapshotZeiten)
	k.anmeldeAPI(m)
	m.Handle("/api/", k.geschuetzt(k.AdminAPI()))
	m.Handle("/", oberflaeche)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		// Schutz vor DNS-Rebinding: nur bekannte Namen und Adressen bedienen.
		if !k.hostErlaubt(r) {
			fehler(w, http.StatusMisdirectedRequest, "Bitte die Oberfläche über ihren eigenen Namen oder ihre Adresse öffnen.")
			return
		}
		m.ServeHTTP(w, r)
	})
}

func (k *Knoten) hostErlaubt(r *http.Request) bool {
	h := (&url.URL{Host: r.Host}).Hostname()
	if e := k.E(); e.WebName() == "" || strings.EqualFold(h, e.Hostname) || strings.EqualFold(h, e.WebName()) || h == "localhost" {
		return true
	}
	return strings.Trim(h, "0123456789.") == "" || strings.Contains(h, ":")
}

// TLS liefert die Servereinstellungen.
func (k *Knoten) TLS() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: k.Zert.Liefern}
}
