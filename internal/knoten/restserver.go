package knoten

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// restServer ist ein rest-server-Prozess, der nur über einen Unix-Socket in
// einem privaten Ordner erreichbar ist.
type restServer struct {
	socket string
	args   []string
	proxy  *httputil.ReverseProxy
}

func neuerServer(wurzel, name string, nurAnhaengen bool) *restServer {
	ordner, err := os.MkdirTemp("", "tb-"+name+"-")
	if err != nil {
		slog.Error("rest-server", "fehler", err)
	}
	s := &restServer{socket: filepath.Join(ordner, "s")}
	s.args = []string{"--path", wurzel, "--listen", "unix:" + s.socket, "--no-auth"}
	if nurAnhaengen {
		s.args = append(s.args, "--append-only")
	}
	t := &http.Transport{MaxIdleConnsPerHost: 32, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", s.socket)
	}}
	s.proxy = &httputil.ReverseProxy{Transport: t, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0),
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host = "http", "rest"
			r.Out.Header.Del("Authorization")
			r.Out.Header.Del(FensterKopf)
		}}
	return s
}

func (s *restServer) lauf(ctx context.Context) error {
	_ = os.Remove(s.socket)
	c := exec.CommandContext(ctx, "rest-server", s.args...) //nolint:gosec // feste Argumente
	c.Stderr = os.Stderr
	c.Cancel = func() error { return c.Process.Signal(os.Interrupt) }
	c.WaitDelay = 10 * time.Second
	return c.Run()
}

func (s *restServer) dauerhaft(ctx context.Context) {
	for ok := true; ok; ok = schlafe(ctx, time.Second) {
		if err := s.lauf(ctx); err != nil && ctx.Err() == nil {
			slog.Error("rest-server beendet, wird neu gestartet", "fehler", err)
		}
	}
}

func (s *restServer) bereit(ctx context.Context) bool {
	for range 100 {
		if c, err := net.Dial("unix", s.socket); err == nil {
			_ = c.Close()
			return true
		}
		if !schlafe(ctx, 50*time.Millisecond) {
			return false
		}
	}
	return false
}
