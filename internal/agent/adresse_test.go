package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNeueAdresse(t *testing.T) {
	a, _ := testAgent(t, func(*Agent) {})
	alt := a.lies().Host
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, tok, _ := r.BasicAuth(); id != "g1" || tok != "t1" {
			http.Error(w, "unbekannt", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	s.StartTLS()
	defer s.Close()
	neu := strings.TrimPrefix(s.URL, "https://")
	if err := a.NeueAdresse(context.Background(), neu); err == nil {
		t.Fatal("ohne Kopplung angenommen")
	}
	setze := func(token string) {
		if err := a.aendere(func(z *Zustand) { z.Zugang.ID, z.Zugang.Token = "g1", token }); err != nil {
			t.Fatal(err)
		}
	}
	setze("falsch")
	for _, h := range []string{neu, "127.0.0.1:1", "kein name"} {
		if err := a.NeueAdresse(context.Background(), h); err == nil || a.lies().Host != alt {
			t.Fatal("unbrauchbare Adresse übernommen:", h, err)
		}
	}
	setze("t1")
	if err := a.NeueAdresse(context.Background(), " https://"+neu+"/ "); err != nil || a.lies().Host != neu {
		t.Fatal(err, a.lies().Host)
	}
}
