package agent

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image/png"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"

	"tandembackup/internal/protokoll"
)

// UIAdresse ist unter Windows die lokale Oberfläche, nur auf dem Gerät selbst
// erreichbar. Sonst ist sie nur der Name in Anfragen über den Socket.
const UIAdresse = "127.0.0.1:8484"

const keks = "tb_agent"

var snapRE = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// Lokal ist die Schnittstelle des Agents. Unter Linux öffnet nur root ihren
// Socket. Unter Windows gehört die Oberfläche dazu: Andere Benutzer des Geräts kommen ohne
// Schlüssel nicht hinein, fremde Webseiten wegen Host- und Kopfprüfung nicht.
func (a *Agent) Lokal(oberflaeche http.Handler) http.Handler {
	m := http.NewServeMux()
	auf := func(muster string, f func(r *http.Request) (any, error)) {
		m.HandleFunc(muster, func(w http.ResponseWriter, r *http.Request) {
			v, err := f(r)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		})
	}
	ok := map[string]bool{"ok": true}
	lies := func(r *http.Request, v any) error {
		if json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v) != nil {
			return errors.New("Ungültige Eingabe")
		}
		return nil
	}
	auf("GET /api/zustand", func(*http.Request) (any, error) { return a.sicht(), nil })
	auf("POST /api/koppeln", func(r *http.Request) (any, error) {
		var in struct{ Host, IP, Code, Name string }
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		if err := a.Koppeln(r.Context(), in.Host, in.IP, in.Code, in.Name); err != nil {
			return nil, err
		}
		a.melden(r.Context())
		return ok, nil
	})
	auf("POST /api/node", func(r *http.Request) (any, error) {
		var in struct{ Host string }
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		if err := a.NeueAdresse(r.Context(), in.Host); err != nil {
			return nil, err
		}
		a.melden(r.Context())
		return ok, nil
	})
	auf("POST /api/einrichten", func(r *http.Request) (any, error) {
		var in struct{ Passwort string }
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		return ok, a.Einrichten(r.Context(), in.Passwort)
	})
	auf("POST /api/bestaetigen", func(r *http.Request) (any, error) {
		var in struct{ Code string }
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		if err := a.Bestaetigen(in.Code); err != nil {
			return nil, err
		}
		go a.melden(context.WithoutCancel(r.Context()))
		return ok, nil
	})
	auf("PUT /api/plaene", func(r *http.Request) (any, error) {
		var l []Plan
		if err := lies(r, &l); err != nil {
			return nil, err
		}
		return ok, a.SetzePlaene(l)
	})
	auf("POST /api/jetzt/{art}", func(r *http.Request) (any, error) {
		if !a.lies().RepoBereit {
			return nil, errors.New("Bitte zuerst das Repository einrichten")
		}
		if art := r.PathValue("art"); !protokoll.GueltigeArt(art) || !a.auftrag(context.WithoutCancel(r.Context()), art) {
			return nil, errors.New("Bitte zuerst die Einrichtung mit dem Prüfcode vom Notfallblatt abschließen")
		}
		return ok, nil
	})
	auf("GET /api/snapshots", func(r *http.Request) (any, error) {
		q, err := liesQuelle(r)
		if err != nil {
			return nil, err
		}
		return a.Snapshots(r.Context(), q)
	})
	auf("GET /api/dateien", a.dateien)
	auf("POST /api/wiederherstellen", func(r *http.Request) (any, error) {
		var in Wiederherstellung
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		if err := in.pruefen(); err != nil {
			return nil, err
		}
		ctx := context.WithoutCancel(r.Context())
		if r.URL.Query().Has("warten") {
			return ok, a.Wiederherstellen(ctx, in)
		}
		go func() { _ = a.Wiederherstellen(ctx, in) }() // Fehler stehen im Protokoll
		return ok, nil
	})
	auf("GET /api/ordner", ordner)
	auf("GET /api/pve", func(r *http.Request) (any, error) {
		if !IstPVE() {
			return map[string]any{"pve": false}, nil
		}
		l, err := Gaeste(r.Context())
		return map[string]any{"pve": true, "gaeste": l}, err
	})
	auf("POST /api/pve/wiederherstellen", func(r *http.Request) (any, error) {
		var in PVEAuftrag
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		return ok, a.StellePVEWieder(context.WithoutCancel(r.Context()), in)
	})
	// Nach eigener Prüfung darf der Nutzer eine Auffälligkeit freigeben.
	auf("POST /api/akzeptieren", func(r *http.Request) (any, error) {
		l, err := a.Snapshots(r.Context(), eigener)
		if err != nil {
			return nil, err
		}
		var ein map[string]int64
		if err := a.ruf(r.Context(), http.MethodGet, "/agent/snapshotzeiten", nil, &ein); err != nil {
			return nil, err
		}
		da := map[string]bool{}
		for _, s := range l {
			da[s.ID] = true
		}
		return ok, a.aendere(func(z *Zustand) {
			for _, s := range auffaellig(l, ein, nil, time.Now()) {
				z.Akzeptiert[s.ID] = true
			}
			for id := range z.Bekannt {
				if !da[id] {
					z.Akzeptiert[id] = true
				}
			}
			z.Akzeptiert["viele"] = true
		})
	})
	m.HandleFunc("GET /api/notfallblatt", a.notfallblatt)
	m.Handle("/", oberflaeche)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		if r.Host != UIAdresse && r.Host != strings.Replace(UIAdresse, "127.0.0.1", "localhost", 1) {
			http.Error(w, "nur lokal erreichbar", http.StatusForbidden)
			return
		}
		if mitWeb && strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			token := r.Header.Get("X-TB-Token")
			if r.Method == http.MethodGet && token == "" { // Links wie das Notfallblatt
				if c, err := r.Cookie(keks); err == nil {
					token = c.Value
				}
			}
			if subtle.ConstantTimeCompare([]byte(token), []byte(a.lies().UIToken)) != 1 {
				http.Error(w, "Bitte die Oberfläche über „tandembackup-agent oeffnen“ oder das Startmenü öffnen", http.StatusUnauthorized)
				return
			}
			if r.Header.Get("X-TB-Token") != "" {
				http.SetCookie(w, &http.Cookie{Name: keks, Value: token, Path: "/api/", HttpOnly: true, SameSite: http.SameSiteStrictMode}) //nolint:gosec // localhost ohne TLS
			}
		}
		m.ServeHTTP(w, r)
	})
}

func (a *Agent) sicht() any {
	z := a.lies()
	a.mu.Lock()
	defer a.mu.Unlock()
	if z.Plaene == nil {
		z.Plaene = []Plan{}
	}
	return map[string]any{"version": a.Version, "system": system(), "name": z.Name, "host": z.Host, "gekoppelt": z.Zugang.ID != "", "gemeinsam": z.Zugang.Gemeinsam, "repo": z.Zugang.Repo,
		"repo_bereit": z.RepoBereit, "bestaetigt": z.Bestaetigt, "verwaltung": z.Verwaltung, "behalten": z.Behalten, "plaene": z.Plaene, "letzte": z.Letzte,
		"lauf": a.laeuft, "protokoll": append([]Protokollzeile{}, a.log...), "kontakt": a.kontakt, "node_fehler": a.nodeFehler}
}

func liesQuelle(r *http.Request) (quelle, error) {
	switch q := quelle(r.URL.Query().Get("quelle")); q {
	case "", eigener:
		return eigener, nil
	case partner:
		return partner, nil
	}
	return "", errors.New("unbekannte Quelle")
}

// DateiEintrag ist ein Knoten im Dateibaum eines Snapshots.
type DateiEintrag struct {
	Name  string    `json:"name"`
	Path  string    `json:"path"`
	Type  string    `json:"type"`
	Size  int64     `json:"size"`
	Mtime time.Time `json:"mtime"`
}

func (a *Agent) dateien(r *http.Request) (any, error) {
	q, err := liesQuelle(r)
	if err != nil {
		return nil, err
	}
	snap, pfad := r.URL.Query().Get("snapshot"), path.Clean("/"+r.URL.Query().Get("pfad"))
	if !snapRE.MatchString(snap) {
		return nil, errors.New("Ungültiger Snapshot")
	}
	l := []DateiEintrag{}
	_, err = a.restic(r.Context(), q, func(z []byte) {
		var d DateiEintrag
		if json.Unmarshal(z, &d) == nil && d.Path != "" && d.Path != pfad && path.Dir(d.Path) == pfad {
			l = append(l, d)
		}
	}, "ls", "--json", "--no-lock", snap, pfad)
	sort.Slice(l, func(i, j int) bool {
		if (l[i].Type == "dir") != (l[j].Type == "dir") {
			return l[i].Type == "dir"
		}
		return l[i].Name < l[j].Name
	})
	return l, err
}

// Wiederherstellung ist ein Auftrag aus der lokalen Oberfläche.
type Wiederherstellung struct {
	Snapshot       string   `json:"snapshot"`
	Quelle         quelle   `json:"quelle"`
	Pfade          []string `json:"pfade"`
	Ziel           string   `json:"ziel"`
	Ueberschreiben bool     `json:"ueberschreiben"`
}

func (w Wiederherstellung) pruefen() error {
	if !snapRE.MatchString(w.Snapshot) || w.Quelle != eigener && w.Quelle != partner {
		return errors.New("Bitte einen Snapshot wählen")
	}
	if !filepath.IsAbs(w.Ziel) {
		return errors.New("Bitte einen vollständigen Zielordner angeben")
	}
	for _, p := range w.Pfade {
		if !strings.HasPrefix(p, "/") {
			return errors.New("Ungültiger Pfad")
		}
	}
	return nil
}

var platzhalter = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

// Wiederherstellen schreibt gewählte Dateien an das Ziel.
func (a *Agent) Wiederherstellen(ctx context.Context, w Wiederherstellung) error {
	a.arbeit.Lock()
	defer a.arbeit.Unlock()
	a.setzeLauf(Lauf{Aktiv: true, Was: "Wiederherstellung nach " + w.Ziel, Beginn: time.Now().Unix()})
	defer a.setzeLauf(Lauf{})
	arg := []string{"restore", "--json", "--no-lock", w.Snapshot, "--target", w.Ziel, "--overwrite", map[bool]string{true: "always", false: "never"}[w.Ueberschreiben]}
	for _, p := range w.Pfade {
		arg = append(arg, "--include", platzhalter.Replace(p))
	}
	var dateien, bytes int64
	_, err := a.restic(ctx, w.Quelle, func(z []byte) {
		var s struct {
			Typ     string  `json:"message_type"`
			Anteil  float64 `json:"percent_done"`
			Dateien int64   `json:"files_restored"`
			Bytes   int64   `json:"bytes_restored"`
		}
		if json.Unmarshal(z, &s) != nil {
			return
		}
		switch s.Typ {
		case "status":
			a.anteil(s.Anteil, "")
		case "summary":
			dateien, bytes = s.Dateien, s.Bytes
		}
	}, arg...)
	if err != nil {
		a.notiz(false, "Wiederherstellung nach "+w.Ziel+" unvollständig: "+err.Error())
		return err
	}
	a.notiz(true, fmt.Sprintf("Wiederherstellung nach %s fertig: %d Dateien, %.1f MB", w.Ziel, dateien, float64(bytes)/1e6))
	return nil
}

// ordner listet Ordner des Geräts zur Auswahl für einen Plan.
func ordner(r *http.Request) (any, error) {
	p := r.URL.Query().Get("pfad")
	if p == "" {
		return map[string]any{"pfad": "", "ordner": laufwerke()}, nil
	}
	if !filepath.IsAbs(p) {
		return nil, errors.New("Ungültiger Pfad")
	}
	l, err := os.ReadDir(p)
	if err != nil {
		return nil, errors.New("Der Ordner ist nicht lesbar")
	}
	namen := []string{}
	for _, d := range l {
		if d.IsDir() {
			namen = append(namen, filepath.Join(p, d.Name()))
		}
	}
	slices.Sort(namen)
	return map[string]any{"pfad": p, "eltern": filepath.Dir(p), "ordner": namen}, nil
}

var blatt = template.Must(template.New("").Parse(`<!doctype html><html lang="de"><meta charset="utf-8"><title>Notfallblatt</title>
<style>body{font:15px/1.5 system-ui,sans-serif;max-width:46rem;margin:2rem auto;padding:0 1rem;color:#111;background:#fff}
code,.p{font-family:ui-monospace,monospace}.p{overflow:hidden;font-size:1.35rem;border:2px solid #111;padding:.8rem;margin:.5rem 0;word-break:break-all}
pre{background:#f3f3f3;padding:.7rem;white-space:pre-wrap;word-break:break-all}td{padding:.15rem 1rem .15rem 0;vertical-align:top}.w{border:2px solid #b00;padding:.7rem}img{float:right;width:9rem;margin-left:1rem}h2{clear:both}@media print{body{margin:0}}</style>
<h1>Notfallblatt TandemBackup</h1>
<p class="w"><strong>Ohne dieses Passwort sind die Daten endgültig verloren.</strong> Niemand kann es zurücksetzen. Drucke dieses Blatt zweimal aus und bewahre es getrennt von den Geräten auf, zum Beispiel im Bankschließfach und bei einer Vertrauensperson. Gib es nicht deinem Tandempartner, wenn er deine Daten nicht lesen soll.</p>
<h2>Repository-Passwort</h2><img src="{{.QR}}" alt="QR-Code des Passworts"><div class="p">{{.Passwort}}</div><p>Die Bindestriche gehören zum Passwort.</p>
<table><tr><td>Repository</td><td><code>{{.Repo}}</code></td></tr><tr><td>Eigener Node</td><td><code>{{.Host}}</code></td></tr><tr><td>Erstellt</td><td>{{.Datum}} auf {{.Name}}</td></tr></table>
<h2>Wiederherstellen ohne diese Software</h2>
<ol><li>Das Programm <code>restic</code> von restic.net auf einem beliebigen Computer installieren.</li>
<li>Den Datenträger eines der beiden Nodes anschließen. Unter Windows hilft WSL, da der Datenträger mit einem Linux-Dateisystem formatiert ist.</li>
<li>Der Ordner ist auf dem eigenen Datenträger <code>eigene/{{.Repo}}</code>, auf dem Datenträger des Partners <code>gast/{{.Repo}}</code>.</li>
<li>Diese Befehle ausführen und das Passwort eingeben:
<pre>restic -r /mnt/platte/gast/{{.Repo}} --no-lock snapshots
restic -r /mnt/platte/gast/{{.Repo}} --no-lock restore latest --target /tmp/wiederhergestellt</pre></li>
<li>Sichern mehrere Geräte gemeinsam, zuerst mit <code>snapshots</code> den richtigen Eintrag suchen und statt <code>latest</code> dessen Kennung angeben.</li>
<li>Ist der aktuelle Stand unbrauchbar, liegen ältere Stände im Ordner <code>rueckfall</code>.</li></ol>
<h2>Prüfcode</h2><p>Gib diesen Code im Agent ein, wenn das ausgedruckte Blatt sicher abgelegt ist:</p><div class="p">{{.Code}}</div></html>`))

var blattText = texttemplate.Must(texttemplate.New("").Parse(`
NOTFALLBLATT TANDEMBACKUP

Ohne dieses Passwort sind die Daten endgültig verloren. Niemand kann es
zurücksetzen. Schreibe es zweimal ab und bewahre es getrennt von den Geräten auf.

  Passwort:    {{.Passwort}}
               (die Bindestriche gehören dazu)
  Repository:  {{.Repo}}
  Node:        {{.Host}}
  Erstellt:    {{.Datum}} auf {{.Name}}

Wiederherstellen ohne diese Software: restic von restic.net installieren und den
Datenträger eines der beiden Nodes anschließen. Der Ordner heißt dort
eigene/{{.Repo}} oder beim Partner gast/{{.Repo}}.

  restic -r /mnt/platte/gast/{{.Repo}} --no-lock snapshots
  restic -r /mnt/platte/gast/{{.Repo}} --no-lock restore latest --target /tmp/wiederhergestellt

Sichern mehrere Geräte gemeinsam, statt latest die Kennung aus snapshots angeben.
Ist der aktuelle Stand unbrauchbar, liegen ältere Stände im Ordner rueckfall.

  Prüfcode:    {{.Code}}   (bestätigt im Agent, dass dieses Blatt sicher abgelegt ist)

`))

func (a *Agent) notfallblatt(w http.ResponseWriter, r *http.Request) {
	z := a.lies()
	b, err := os.ReadFile(a.datei("passwort"))
	if err != nil || !z.RepoBereit {
		http.Error(w, "Bitte zuerst das Repository einrichten", http.StatusConflict)
		return
	}
	p := strings.TrimSpace(string(b))
	if r.URL.Query().Get("form") == "text" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_ = blattText.Execute(w, map[string]any{"Passwort": p, "Repo": z.Zugang.Repo, "Host": z.Host, "Name": z.Name, "Datum": time.Now().Format("02.01.2006"), "Code": z.Pruefcode})
		return
	}
	var bild bytes.Buffer
	if q, err := qr.Encode(p, qr.M, qr.Auto); err == nil {
		if q, err = barcode.Scale(q, 300, 300); err == nil {
			_ = png.Encode(&bild, q)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = blatt.Execute(w, map[string]any{"Passwort": p, "Repo": z.Zugang.Repo, "Host": z.Host, "Name": z.Name, "Datum": time.Now().Format("02.01.2006"), "Code": z.Pruefcode,
		"QR": template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(bild.Bytes()))}) //nolint:gosec // selbst erzeugtes Bild
}

// Bedienen startet die lokale Schnittstelle, h ist die Oberfläche für Windows.
func (a *Agent) Bedienen(ctx context.Context, h http.Handler) error {
	l, err := horchen(a.Ordner)
	if err != nil {
		return err
	}
	s := &http.Server{Handler: a.Lokal(h), ReadHeaderTimeout: 10 * time.Second}
	go func() { <-ctx.Done(); _ = s.Close() }()
	if err := s.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
