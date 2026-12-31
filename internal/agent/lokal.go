package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image/png"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"

	"tandembackup/internal/protokoll"
)

var snapRE = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// Offen nennt die Aufrufe, die unter Windows jeder angemeldete Benutzer darf.
// Sie verraten weder Passwort noch Pfade.
func Offen(methode, pfad string) bool {
	return methode == http.MethodGet && pfad == "/api/status" || methode == http.MethodPost && pfad == "/api/jetzt/sicherung"
}

// NurOffen lässt nur diese Aufrufe durch.
func (a *Agent) nurOffen(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !Offen(r.Method, r.URL.Path) {
			http.Error(w, "Bitte mit Administratorrechten ausführen", http.StatusForbidden)
			return
		}
		a.mu.Lock()
		aktiv := a.laeuft.Aktiv
		a.mu.Unlock()
		if r.Method == http.MethodPost && aktiv { // sonst ließen sich beliebig viele Läufe anstellen
			http.Error(w, "Es läuft gerade schon eine Aufgabe", http.StatusConflict)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Kurzstatus ist die Anzeige im Infobereich von Windows.
type Kurzstatus struct {
	Version      string  `json:"version"`
	Eingerichtet bool    `json:"eingerichtet"`
	NodeDa       bool    `json:"node_da"`
	Plan         bool    `json:"plan"`
	Aktiv        bool    `json:"aktiv"`
	Anteil       float64 `json:"anteil"`
	Letzte       int64   `json:"letzte"` // älteste letzte Sicherung aller Pläne
	Update       string  `json:"update"` // neue Version, die der Node bereithält
	Fehler       bool    `json:"fehler"` // letzter Versuch eines Plans gescheitert
}

func (a *Agent) kurzstatus() Kurzstatus {
	z := a.lies()
	a.mu.Lock()
	k := Kurzstatus{Version: a.Version, Eingerichtet: z.Zugang.ID != "" && z.RepoBereit && z.Bestaetigt, NodeDa: a.nodeFehler == "", Aktiv: a.laeuft.Aktiv, Anteil: a.laeuft.Anteil, Update: a.neueVersion}
	a.mu.Unlock()
	for _, p := range z.Plaene {
		if !p.Aktiv {
			continue
		}
		l := z.Letzte[p.Name]
		if !k.Plan || l < k.Letzte {
			k.Letzte = l
		}
		k.Plan = true
		k.Fehler = k.Fehler || !k.Aktiv && z.Versuch[p.Name] > l
	}
	return k
}

// Lokal ist die Schnittstelle des Agents für Kommandozeile und Windows-Programm.
// Wer sie erreicht, regelt das Betriebssystem, siehe horchen.
func (a *Agent) Lokal() http.Handler {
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
	auf("GET /api/status", func(*http.Request) (any, error) { return a.kurzstatus(), nil })
	auf("GET /api/zustand", func(*http.Request) (any, error) { return a.sicht(), nil })
	auf("GET /api/protokoll", func(*http.Request) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.protokoll(maxProtokoll), nil
	})
	auf("POST /api/koppeln", func(r *http.Request) (any, error) {
		var in struct{ Host, IP, Code, Name string }
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		if err := a.Koppeln(r.Context(), in.Host, in.IP, in.Code, in.Name); err != nil {
			return nil, err
		}
		a.notiz(true, "Gekoppelt mit "+a.lies().Host)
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
		a.notiz(true, "Neue Adresse des Nodes: "+a.lies().Host)
		a.melden(r.Context())
		return ok, nil
	})
	auf("POST /api/einrichten", func(r *http.Request) (any, error) {
		var in struct{ Passwort string }
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		if err := a.Einrichten(r.Context(), in.Passwort); err != nil {
			return nil, err
		}
		a.notiz(true, map[bool]string{true: "Neues Repository angelegt", false: "Vorhandenem Repository beigetreten"}[in.Passwort == ""])
		return ok, nil
	})
	auf("POST /api/bestaetigen", func(r *http.Request) (any, error) {
		var in struct{ Code string }
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		if err := a.Bestaetigen(in.Code); err != nil {
			return nil, err
		}
		a.notiz(true, "Ablage des Notfallblatts bestätigt")
		go a.melden(context.WithoutCancel(r.Context()))
		return ok, nil
	})
	auf("PUT /api/plaene", func(r *http.Request) (any, error) {
		var l []Plan
		if err := lies(r, &l); err != nil {
			return nil, err
		}
		vorher := a.lies().Plaene
		if err := a.SetzePlaene(l); err != nil {
			return nil, err
		}
		a.notizPlaene(vorher, l)
		return ok, nil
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
	auf("POST /api/update", func(r *http.Request) (any, error) {
		return ok, a.Aktualisieren(context.WithoutCancel(r.Context()))
	})
	auf("PUT /api/update", func(r *http.Request) (any, error) {
		var in struct{ Automatisch bool }
		if err := lies(r, &in); err != nil {
			return nil, err
		}
		if err := a.aendere(func(z *Zustand) { z.UpdateAuto = in.Automatisch }); err != nil {
			return nil, err
		}
		a.notiz(true, map[bool]string{true: "Automatische Updates eingeschaltet", false: "Automatische Updates ausgeschaltet"}[in.Automatisch])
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
		a.notiz(true, "Auffälligkeiten geprüft und freigegeben")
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
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		m.ServeHTTP(w, r)
	})
}

func (a *Agent) sicht() any {
	z, update := a.lies(), a.updateSicht()
	a.mu.Lock()
	defer a.mu.Unlock()
	if z.Plaene == nil {
		z.Plaene = []Plan{}
	}
	return map[string]any{"version": a.Version, "system": system(), "name": z.Name, "host": z.Host, "gekoppelt": z.Zugang.ID != "", "gemeinsam": z.Zugang.Gemeinsam, "repo": z.Zugang.Repo,
		"repo_bereit": z.RepoBereit, "bestaetigt": z.Bestaetigt, "verwaltung": z.Verwaltung, "behalten": z.Behalten, "plaene": z.Plaene, "letzte": z.Letzte,
		"lauf": a.laeuft, "protokoll": a.protokoll(maxSicht), "kontakt": a.kontakt, "node_fehler": a.nodeFehler, "update": update}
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
	a.notiz(true, "Wiederherstellung nach "+w.Ziel+" begonnen, Stand "+w.Snapshot[:min(8, len(w.Snapshot))]+", Quelle: "+w.Quelle.name())
	b := protokoll.Bericht{Art: protokoll.Wiederherstellung, Partner: w.Quelle == partner, Start: time.Now().Unix()}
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
	b.Gelesen = bytes
	return a.wiederhergestellt(ctx, b, fmt.Sprintf("Wiederherstellung nach %s, %d Dateien", w.Ziel, dateien), err)
}

// wiederhergestellt hält das Ergebnis fest. Der Node erfährt weder Ziel noch Namen.
func (a *Agent) wiederhergestellt(ctx context.Context, b protokoll.Bericht, titel string, err error) error {
	b.OK, b.Code, b.Ende = err == nil, codeVon(err), time.Now().Unix()
	if err != nil {
		a.notiz(false, titel+": unvollständig. "+err.Error())
	} else {
		a.notiz(true, titel+": erfolgreich, "+b.Kennzahlen())
	}
	a.berichten(ctx, b)
	return err
}

func (q quelle) name() string {
	if q == partner {
		return "Kopie beim Partner"
	}
	return "eigener Node"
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
	if r.URL.Query().Get("form") == "json" { // das Windows-Programm druckt selbst
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"passwort": p, "repo": z.Zugang.Repo, "host": z.Host, "name": z.Name, "datum": time.Now().Format("02.01.2006"), "code": z.Pruefcode, "qr": bild.Bytes()})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = blatt.Execute(w, map[string]any{"Passwort": p, "Repo": z.Zugang.Repo, "Host": z.Host, "Name": z.Name, "Datum": time.Now().Format("02.01.2006"), "Code": z.Pruefcode,
		"QR": template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(bild.Bytes()))}) //nolint:gosec // selbst erzeugtes Bild
}

// Bedienen startet die lokale Schnittstelle.
func (a *Agent) Bedienen(ctx context.Context) error {
	alle, offen, err := horchen(a.Ordner)
	if err != nil {
		return err
	}
	fehler := make(chan error, 2)
	start := func(l net.Listener, h http.Handler) {
		s := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
		go func() { <-ctx.Done(); _ = s.Close() }()
		go func() { fehler <- s.Serve(l) }()
	}
	start(alle, a.Lokal())
	if offen != nil {
		start(offen, a.nurOffen(a.Lokal()))
	}
	if err := <-fehler; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
