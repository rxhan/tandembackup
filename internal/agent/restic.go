package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// quelle ist der Weg zum Repository.
type quelle string

const (
	eigener quelle = "r" // eigener Node
	partner quelle = "b" // Kopie beim Partner, über den eigenen Node, nur lesend
)

func findeRestic() string {
	name := "restic"
	if runtime.GOOS == "windows" {
		name = "restic.exe"
	}
	if p, err := os.Executable(); err == nil {
		for _, o := range []string{"/usr/lib/tandembackup-agent", filepath.Dir(p)} {
			if _, err := os.Stat(filepath.Join(o, name)); err == nil {
				return filepath.Join(o, name)
			}
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return name
}

// proxyStarten öffnet auf localhost einen Zugang zum Node. restic braucht so
// weder Zertifikate noch DNS noch die Zugangsdaten. Der Pfad ist geheim.
func (a *Agent) proxyStarten(ctx context.Context) error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	a.proxy = "http://" + l.Addr().String() + "/" + a.geheim
	p := &httputil.ReverseProxy{Transport: a.client.Transport, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0),
		Rewrite: func(r *httputil.ProxyRequest) {
			z := a.lies()
			r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = "https", z.Host, z.Host
			r.Out.URL.Path = strings.TrimPrefix(r.In.URL.Path, "/"+a.geheim)
			r.Out.SetBasicAuth(z.Zugang.ID, z.Zugang.Token)
			a.mu.Lock()
			f := a.fenster
			a.mu.Unlock()
			if f != "" && strings.HasPrefix(r.Out.URL.Path, "/r/") {
				r.Out.Header.Set("X-TB-Fenster", f)
			}
		}}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/"+a.geheim+"/r/") && !strings.HasPrefix(r.URL.Path, "/"+a.geheim+"/b/") {
			http.NotFound(w, r)
			return
		}
		p.ServeHTTP(w, r)
	})}
	go func() { _ = srv.Serve(l) }()
	go func() { <-ctx.Done(); _ = srv.Close() }()
	return nil
}

// resticFehler trägt den festen Code für den Node und die Details fürs Gerät.
type resticFehler struct {
	code, text string
}

func (f resticFehler) Error() string { return f.text }

func codeVon(err error) string {
	var f resticFehler
	if errors.As(err, &f) {
		return f.code
	}
	if err != nil {
		return "unbekannt"
	}
	return ""
}

func (a *Agent) befehl(ctx context.Context, q quelle, arg ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, a.Restic, append([]string{"--cache-dir", a.datei("cache")}, arg...)...) //nolint:gosec // Argumente baut nur der Agent
	c.Env = append(os.Environ(), "RESTIC_PASSWORD_FILE="+a.datei("passwort"), "RESTIC_PROGRESS_FPS=1")
	c.Env = append(c.Env, "RESTIC_REPOSITORY=rest:"+a.proxy+"/"+string(q)+"/"+a.lies().Zugang.Repo+"/")
	c.Cancel = func() error { return beende(c.Process) }
	c.WaitDelay = 30 * time.Second
	verstecken(c)
	return c
}

// restic führt restic aus. zeile bekommt jede Ausgabezeile, sonst wird die
// Ausgabe gesammelt zurückgegeben.
func (a *Agent) restic(ctx context.Context, q quelle, zeile func([]byte), arg ...string) ([]byte, error) {
	c := a.befehl(ctx, q, arg...)
	var fehl grenzPuffer
	c.Stderr = &fehl
	var aus bytes.Buffer
	if zeile == nil {
		c.Stdout = &aus
		err := a.deute(c.Run(), &fehl)
		return aus.Bytes(), err
	}
	p, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, a.deute(err, &fehl)
	}
	s := bufio.NewScanner(p)
	s.Buffer(nil, 16<<20)
	for s.Scan() {
		zeile(s.Bytes())
	}
	_, _ = io.Copy(io.Discard, p)
	return nil, a.deute(c.Wait(), &fehl)
}

type grenzPuffer struct{ bytes.Buffer }

func (g *grenzPuffer) Write(b []byte) (int, error) {
	if g.Len() < 16<<10 {
		_, _ = g.Buffer.Write(b)
	}
	return len(b), nil
}

func (a *Agent) deute(err error, fehl *grenzPuffer) error {
	if err == nil {
		return nil
	}
	text := strings.TrimSpace(strings.ReplaceAll(fehl.String(), a.geheim, "…"))
	var e *exec.ExitError
	code := "unbekannt"
	if errors.As(err, &e) {
		switch e.ExitCode() {
		case 3:
			code = "unvollstaendig"
		case 10:
			code = "kein_repo"
		case 11:
			code = "gesperrt"
		case 12:
			code = "passwort"
		}
	} else if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		text = "Das Programm restic fehlt. Bitte den Agent neu installieren."
	}
	if code == "unbekannt" && (strings.Contains(text, "507") || strings.Contains(text, "Insufficient Storage")) {
		code = "platte_voll"
	}
	if code == "unbekannt" && (strings.Contains(text, "502 Bad Gateway") || strings.Contains(text, "connection refused")) {
		code = "verbindung"
	}
	return resticFehler{code, fmt.Sprintf("restic: %v: %s", err, text)}
}

// Snapshot ist ein Eintrag von „restic snapshots --json“.
type Snapshot struct {
	ID      string    `json:"id"`
	Time    time.Time `json:"time"`
	Host    string    `json:"hostname"`
	Paths   []string  `json:"paths"`
	Tags    []string  `json:"tags"`
	Summary struct {
		Bytes int64 `json:"total_bytes_processed"`
		Files int64 `json:"total_files_processed"`
	} `json:"summary"`
}

// Snapshots listet alle Sicherungen.
func (a *Agent) Snapshots(ctx context.Context, q quelle) ([]Snapshot, error) {
	b, err := a.restic(ctx, q, nil, "snapshots", "--json", "--no-lock")
	if err != nil {
		return nil, err
	}
	l := []Snapshot{}
	err = json.Unmarshal(b, &l)
	return l, err
}
