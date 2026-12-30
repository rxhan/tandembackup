package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testAgent ist mit einem Node gekoppelt, der jede Sicherung ablehnt.
func testAgent(t *testing.T, healthz func(*Agent)) (*Agent, *atomic.Int64) {
	t.Helper()
	a, err := Neu(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	var versuche atomic.Int64
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			healthz(a)
		case "/agent/bereit":
			versuche.Add(1)
			_, _ = w.Write([]byte(`{"code":"verbindung"}`))
		}
	}))
	t.Cleanup(s.Close)
	a.client = s.Client()
	if err := a.aendere(func(z *Zustand) {
		z.Host = strings.TrimPrefix(s.URL, "https://")
		z.RepoBereit, z.Bestaetigt = true, true
		z.Plaene = []Plan{{Name: "Dokumente", Art: "dateien", Zeit: "20:00", Aktiv: true}}
	}); err != nil {
		t.Fatal(err)
	}
	return a, &versuche
}

func TestPlanenHaeltSperre(t *testing.T) {
	frei := false
	a, versuche := testAgent(t, func(a *Agent) {
		if a.arbeit.TryLock() {
			frei = true
			a.arbeit.Unlock()
		}
	})
	a.planen(context.Background())
	a.arbeit.Lock() // wartet auf das Ende der Sicherung
	if n := versuche.Load(); n != 1 {
		t.Fatal("genau eine Sicherung erwartet:", n)
	}
	a.planen(context.Background()) // darf bei laufender Arbeit nicht hängen
	a.arbeit.Unlock()
	if frei {
		t.Fatal("zwischen Prüfung und Start konnte eine zweite Sicherung beginnen")
	}
	a.planen(context.Background())
	a.arbeit.Lock()
	defer a.arbeit.Unlock()
	if n := versuche.Load(); n != 1 {
		t.Fatal("gerade versuchter Plan lief noch einmal:", n)
	}
}

func TestZustandParallel(t *testing.T) {
	a, _ := testAgent(t, func(*Agent) {})
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 50 {
			_ = a.aendere(func(z *Zustand) { z.Letzte["x"] = time.Now().UnixNano() })
		}
	})
	for range 2000 {
		for range a.lies().Letzte {
			continue
		}
	}
	wg.Wait()
}
