package knoten

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"tandembackup/internal/db"
	"tandembackup/internal/lager"
)

// FensterKopf trägt das Einmal-Zugangsgeheimnis des Wartungsfensters.
const FensterKopf = "X-TB-Fenster"

var restRE = regexp.MustCompile(`^(config|(data|index|keys|locks|snapshots)/([0-9a-f]{64})?)?$`)

// tor regelt Schreibzugriffe je Repository. Uploads halten es lesend, ein
// Wartungsfenster schließt es für alle anderen.
type tor struct {
	mu       sync.RWMutex
	token    string // Hash, leer = kein Fenster offen
	geraet   string
	ablauf   time.Time
	schliess context.CancelFunc
}

func (k *Knoten) tor(art, id string) *tor {
	k.mu.Lock()
	defer k.mu.Unlock()
	t := k.tore[art+"/"+id]
	if t == nil {
		t = &tor{}
		k.tore[art+"/"+id] = t
	}
	return t
}

func (t *tor) offen() bool { return t.token != "" && time.Now().Before(t.ablauf) }

func gleich(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// zaehlLeser zählt gelesene Bytes.
type zaehlLeser struct {
	io.ReadCloser
	n int64
}

func (z *zaehlLeser) Read(p []byte) (int, error) {
	n, err := z.ReadCloser.Read(p)
	z.n += int64(n)
	return n, err
}

type antwort struct {
	http.ResponseWriter
	code int
	n    int64
}

func (a *antwort) WriteHeader(c int) { a.code = c; a.ResponseWriter.WriteHeader(c) }
func (a *antwort) Write(b []byte) (int, error) {
	if a.code == 0 {
		a.code = http.StatusOK
	}
	n, err := a.ResponseWriter.Write(b)
	a.n += int64(n)
	return n, err
}
func (a *antwort) Unwrap() http.ResponseWriter { return a.ResponseWriter }

func fehler(w http.ResponseWriter, code int, text string) { http.Error(w, text, code) }

func (k *Knoten) geraetVon(r *http.Request) (db.Geraet, error) {
	id, token, ok := r.BasicAuth()
	if !ok {
		return db.Geraet{}, errors.New("Anmeldung fehlt")
	}
	g, err := k.DB.Geraet(r.Context(), id)
	if err != nil || !gleich(g.TokenHash, hash(token)) {
		return db.Geraet{}, errors.New("Zugangsdaten ungültig")
	}
	if g.Gesperrt {
		return db.Geraet{}, errors.New("Dieses Gerät ist gesperrt")
	}
	return g, nil
}

func verweigern(w http.ResponseWriter, err error) {
	w.Header().Set("WWW-Authenticate", `Basic realm="TandemBackup"`)
	fehler(w, http.StatusUnauthorized, err.Error())
}

// repoZugriff prüft und leitet einen Zugriff im restic-REST-Protokoll weiter.
// nachher läuft nach jedem erfolgreichen Upload.
func (k *Knoten) repoZugriff(w http.ResponseWriter, r *http.Request, art, id, rest string, nachher func(typ, name string, bytes int64)) (rein, raus int64) {
	if !lager.GueltigeID(id) || !restRE.MatchString(rest) {
		fehler(w, http.StatusNotFound, "nicht gefunden")
		return 0, 0
	}
	t := k.tor(art, id)
	srv := k.anhaengen
	schreibt := r.Method == http.MethodPost || r.Method == http.MethodDelete
	typ, name, _ := strings.Cut(rest, "/")
	// Auch beim Lesen: Ein leerer Einhängepunkt sähe sonst aus wie „kein Repository“.
	if err := k.L.Bereit(); err != nil {
		k.ereignis("fehler", "speicher", err.Error()+".")
		fehler(w, http.StatusServiceUnavailable, err.Error())
		return 0, 0
	}
	if schreibt {
		if r.Method == http.MethodPost && typ != "locks" && k.L.Frei() < max(r.ContentLength, 0) {
			k.ereignis("fehler", "speicher", lager.ErrVoll.Error()+".")
			fehler(w, http.StatusInsufficientStorage, lager.ErrVoll.Error())
			return 0, 0
		}
		t.mu.RLock()
		defer t.mu.RUnlock()
		if t.offen() {
			if !gleich(t.token, hash(r.Header.Get(FensterKopf))) {
				w.Header().Set("Retry-After", "60")
				fehler(w, http.StatusServiceUnavailable, "Wartung läuft, bitte später erneut versuchen")
				return 0, 0
			}
			srv = k.schreiben
		} else if r.Header.Get(FensterKopf) != "" {
			fehler(w, http.StatusForbidden, "Das Wartungsfenster ist geschlossen")
			return 0, 0
		}
	}
	z := &zaehlLeser{ReadCloser: r.Body}
	r.Body = z
	a := &antwort{ResponseWriter: w}
	r2 := r.Clone(r.Context())
	r2.URL.Path, r2.URL.RawPath = "/"+art+"/"+id+"/"+rest, ""
	if rest == "" {
		r2.URL.RawQuery = "create=true"
	} else {
		r2.URL.RawQuery = ""
	}
	srv.proxy.ServeHTTP(a, r2)
	if r.Method == http.MethodPost && a.code == http.StatusOK {
		if rest == "config" { // rest-server schreibt config ohne fsync
			if h, err := k.configSichern(art, id); err == nil {
				_, _ = k.DB.Exec("UPDATE repos SET config_hash=? WHERE id=? AND art=?", h, id, art)
			}
		}
		if typ != "locks" && name != "" {
			_, _ = k.DB.Exec("UPDATE repos SET bytes=bytes+? WHERE id=? AND art=?", z.n, id, art)
		}
		if nachher != nil {
			nachher(typ, name, z.n)
		}
	}
	return z.n, a.n
}

func (k *Knoten) configSichern(art, id string) (string, error) {
	p := filepath.Join(k.L.Repo(art, id), "config")
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(f, 1<<16))
	if err = errors.Join(err, f.Sync(), f.Close(), lager.SyncOrdner(filepath.Dir(p))); err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// geraeteRepo bedient /r/{repo}/… (eigener Node).
func (k *Knoten) geraeteRepo(w http.ResponseWriter, r *http.Request) {
	g, err := k.geraetVon(r)
	if err != nil {
		verweigern(w, err)
		return
	}
	id := r.PathValue("repo")
	if g.Repo != id {
		fehler(w, http.StatusForbidden, "Dieses Gerät gehört zu einem anderen Repository")
		return
	}
	if r.Header.Get(FensterKopf) != "" && !g.Verwaltung {
		fehler(w, http.StatusForbidden, "Nur das Verwaltungsgerät darf aufräumen")
		return
	}
	rein, raus := k.repoZugriff(w, r, db.Eigene, id, r.PathValue("rest"), func(typ, name string, _ int64) {
		if typ == "snapshots" {
			jetzt := time.Now().Unix()
			_, _ = k.DB.Exec("INSERT OR IGNORE INTO snapshots(id,repo,geraet,zeit) VALUES(?,?,?,?)", name, id, g.ID, jetzt)
			_, _ = k.DB.Exec("UPDATE geraete SET gesichert=? WHERE id=?", jetzt, g.ID)
			weck(k.weck)
		}
	})
	k.verkehr(g.ID, rein, raus)
}

func (k *Knoten) verkehr(geraet string, rein, raus int64) {
	k.zaehler.GeraeteRein.Add(rein)
	k.zaehler.GeraeteRaus.Add(raus)
	if rein+raus > 0 {
		_, _ = k.DB.Exec("UPDATE geraete SET rein=rein+?, raus=raus+? WHERE id=?", rein, raus, geraet)
	}
}

// partnerRepo bedient /b/{repo}/…: die Kopie beim Partner, nur lesend.
func (k *Knoten) partnerRepo(w http.ResponseWriter, r *http.Request) {
	g, err := k.geraetVon(r)
	if err != nil {
		verweigern(w, err)
		return
	}
	id, rest := r.PathValue("repo"), r.PathValue("rest")
	if g.Repo != id || !restRE.MatchString(rest) {
		fehler(w, http.StatusForbidden, "nicht erlaubt")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		fehler(w, http.StatusForbidden, "Die Kopie beim Partner ist nur lesbar")
		return
	}
	resp, err := k.rufPartner(r.Context(), r.Method, "/v1/gast/"+id+"/"+rest, nil, 0, "Accept", r.Header.Get("Accept"), "Range", r.Header.Get("Range"))
	if err != nil {
		fehler(w, http.StatusBadGateway, "Der Node des Partners ist nicht erreichbar")
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	n, _ := io.Copy(w, resp.Body)
	k.zaehler.TunnelRein.Add(n)
	k.verkehr(g.ID, 0, n)
}

// rufPartner ruft den Node des Partners durch den Tunnel. kopf sind Paare.
func (k *Knoten) rufPartner(ctx context.Context, methode, pfad string, body io.Reader, laenge int64, kopf ...string) (*http.Response, error) {
	e := k.E()
	if !e.Gekoppelt() {
		return nil, errors.New("noch nicht mit dem Partner gekoppelt")
	}
	req, err := http.NewRequestWithContext(ctx, methode, fmt.Sprintf("http://[%s]:%d%s", e.PeerTunnel, statusPort, pfad), body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = laenge
	req.Header.Set("Authorization", "Bearer "+e.GastToken)
	for i := 0; i+1 < len(kopf); i += 2 {
		if kopf[i+1] != "" {
			req.Header.Set(kopf[i], kopf[i+1])
		}
	}
	return k.partner.Do(req) //nolint:gosec // nur Tunneladresse, Pfad geprüft
}

// GastAPI ist alles, was der Partner durch den Tunnel erreicht.
func (k *Knoten) GastAPI() http.Handler {
	m := http.NewServeMux()
	angemeldet := func(r *http.Request) bool {
		h := k.E().GastTokenHash
		t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		return ok && h != "" && gleich(h, hash(t))
	}
	m.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		s := PeerStatus{API: 1, Version: k.Version, Bestaetigt: map[string]bool{}}
		if angemeldet(r) {
			s.Limit = int64(k.E().GastLimitGB) * 1e9
			s.Belegt = k.gastBelegt(r.Context())
			s.Frei = max(0, min(s.Limit-s.Belegt, k.L.Frei()))
			if k.L.Bereit() != nil {
				s.Frei = 0
			}
			l, _ := k.DB.Repos(r.Context(), db.Gast)
			for _, x := range l {
				s.Bestaetigt[x.ID] = x.Bestaetigt
			}
		}
		_ = json.NewEncoder(w).Encode(s)
	})
	m.HandleFunc("GET /v1/probe", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 32<<10)) })
	schutz := func(f http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !angemeldet(r) {
				fehler(w, http.StatusUnauthorized, "Zugang ungültig, bitte neu koppeln")
				return
			}
			f(w, r)
		}
	}
	m.HandleFunc("PUT /v1/gast/{repo}/schluessel", schutz(k.gastSchluessel))
	m.HandleFunc("PUT /v1/gast/{repo}/loeschliste", schutz(k.gastLoeschliste))
	m.HandleFunc("/v1/gast/{repo}/{rest...}", schutz(func(w http.ResponseWriter, r *http.Request) {
		id, rest := r.PathValue("repo"), r.PathValue("rest")
		if r.Method == http.MethodDelete || strings.HasPrefix(rest, "locks") {
			fehler(w, http.StatusForbidden, "nicht erlaubt")
			return
		}
		k.gastEintragen(r.Context(), id)
		if r.Method == http.MethodPost {
			if err := k.gastAnnehmen(r.Context(), id, rest, r.ContentLength); err != nil {
				k.ereignis("warnung", "kontingent", err.Error())
				fehler(w, http.StatusInsufficientStorage, err.Error())
				return
			}
		}
		rein, raus := k.repoZugriff(w, r, db.Gast, id, rest, nil)
		k.zaehler.TunnelRein.Add(rein)
		k.zaehler.TunnelRaus.Add(raus)
	}))
	return m
}

// gastEintragen nimmt einen Ordner auf, der per USB-Platte hierher kam, damit
// er zum Kontingent zählt.
func (k *Knoten) gastEintragen(ctx context.Context, id string) {
	if !lager.GueltigeID(id) {
		return
	}
	if _, err := k.DB.Repo(ctx, db.Gast, id); err == nil {
		return
	}
	if _, err := os.Stat(filepath.Join(k.L.Repo(db.Gast, id), "config")); err != nil {
		return
	}
	if _, err := k.DB.ExecContext(ctx, "INSERT OR IGNORE INTO repos(id,art,name) VALUES(?,?,?)", id, db.Gast, "Kopie des Partners"); err == nil {
		k.nachmessen(db.Gast, id)
	}
}

func (k *Knoten) gastBelegt(ctx context.Context) (n int64) {
	_ = k.DB.QueryRowContext(ctx, "SELECT COALESCE(SUM(bytes),0) FROM repos WHERE art='gast'").Scan(&n)
	return n
}

func (k *Knoten) gastAnnehmen(ctx context.Context, id, rest string, laenge int64) error {
	if !lager.GueltigeID(id) || laenge < 0 && rest != "" {
		return errors.New("ungültige Anfrage")
	}
	limit := int64(k.E().GastLimitGB) * 1e9
	if b := k.gastBelegt(ctx); b+max(laenge, 0) > limit {
		return fmt.Errorf("Das Kontingent des Partners ist erschöpft (%d von %d GB belegt)", b/1e9, limit/1e9)
	}
	if rest == "" {
		var n int
		_ = k.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM repos WHERE art='gast'").Scan(&n)
		if n >= 50 {
			return errors.New("zu viele Repositories")
		}
		_, err := k.DB.ExecContext(ctx, "INSERT OR IGNORE INTO repos(id,art,name) VALUES(?,?,?)", id, db.Gast, "Kopie des Partners")
		return err
	}
	return nil
}

func aktiveSperren(repo string, jetzt time.Time) (n int) {
	l, _ := os.ReadDir(filepath.Join(repo, "locks"))
	for _, d := range l {
		// restic erneuert Sperren alle 5 Minuten; ältere stammen von Abbrüchen.
		if i, err := d.Info(); err == nil && jetzt.Sub(i.ModTime()) < 12*time.Minute {
			n++
		} else if errors.Is(err, fs.ErrNotExist) {
			continue
		}
	}
	return n
}
