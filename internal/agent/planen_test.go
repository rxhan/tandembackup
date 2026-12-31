package agent

import (
	"context"
	"encoding/json"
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

func TestNachholen(t *testing.T) {
	um := func(tag, h, m int) time.Time { return time.Date(2027, 1, tag, h, m, 0, 0, time.Local) }
	gestern := um(9, 20, 5).Unix()
	mit, ohne := Plan{Zeit: "20:00"}, Plan{Zeit: "20:00", NichtNachholen: true}
	for _, x := range []struct {
		name       string
		p          Plan
		letzte     int64
		vorgemerkt int64
		jetzt      time.Time
		faellig    bool
	}{
		{"pünktlich", ohne, gestern, 0, um(10, 20, 0), true},
		{"kurz danach", ohne, gestern, 0, um(10, 20, 45), true},
		{"am nächsten Morgen eingeschaltet, nachholen", mit, gestern, 0, um(11, 8, 0), true},
		{"am nächsten Morgen eingeschaltet, nicht nachholen", ohne, gestern, 0, um(11, 8, 0), false},
		{"durch andere Aufgabe aufgehalten", ohne, gestern, um(10, 20, 0).Unix(), um(10, 23, 0), true},
		{"alte Vormerkung zählt nicht", ohne, gestern, um(9, 20, 0).Unix(), um(10, 23, 0), false},
		{"neuer Plan wartet auf seine Zeit", ohne, 0, 0, um(10, 12, 0), false},
	} {
		n := x.p.termin(x.letzte, x.vorgemerkt, x.jetzt)
		if !n.After(x.jetzt) != x.faellig {
			t.Error(x.name, n)
		}
		if !x.faellig && n.Sub(x.jetzt) > 24*time.Hour {
			t.Error(x.name, "nächster Termin zu spät:", n)
		}
	}
}

func TestPlanenOhneNachholen(t *testing.T) {
	a, versuche := testAgent(t, func(*Agent) {})
	stell := func(vor time.Duration, nicht bool) {
		_ = a.aendere(func(z *Zustand) {
			z.Plaene[0].Zeit, z.Plaene[0].NichtNachholen = time.Now().Add(-vor).Format("15:04"), nicht
			z.Letzte, z.Versuch = map[string]int64{}, map[string]int64{}
		})
	}
	lauf := func() int64 {
		a.planen(context.Background())
		a.arbeit.Lock()
		defer a.arbeit.Unlock()
		return versuche.Load()
	}
	stell(3*time.Hour, true)
	if n := lauf(); n != 0 {
		t.Fatal("verpasster Termin trotzdem nachgeholt")
	}
	stell(5*time.Minute, true)
	a.arbeit.Lock() // eine andere Aufgabe läuft gerade
	a.planen(context.Background())
	a.arbeit.Unlock()
	if len(a.vorgemerkt) != 1 {
		t.Fatal("aufgehaltener Termin nicht vorgemerkt")
	}
	if n := lauf(); n != 1 {
		t.Fatal("aufgehaltener Termin nicht ausgeführt")
	}
	stell(3*time.Hour, false)
	if n := lauf(); n != 2 {
		t.Fatal("Nachholen ist nicht mehr üblich")
	}
}

// Pläne aus älteren Versionen kennen die Einstellung nicht und holen weiter nach.
func TestAlterPlanHoltNach(t *testing.T) {
	var p Plan
	if err := json.Unmarshal([]byte(`{"name":"Dokumente","zeit":"20:00","aktiv":true}`), &p); err != nil || p.NichtNachholen {
		t.Fatal(p, err)
	}
}

// Ein Klick auf „Jetzt sichern“ während der Plan läuft darf keinen zweiten Lauf ergeben.
func TestKeinDoppelterLauf(t *testing.T) {
	a, versuche := testAgent(t, func(*Agent) {})
	p := a.lies().Plaene[0]
	stand := a.erfolgsstand()
	a.mu.Lock()
	a.erfolge = map[string]int{p.Name: 1} // Der Plan wurde fertig, während der Auftrag wartete.
	a.mu.Unlock()
	a.Sichern(context.Background(), p, stand[p.Name])
	if n := versuche.Load(); n != 0 {
		t.Fatal("doppelt gesichert")
	}
	a.Sichern(context.Background(), p, a.erfolgsstand()[p.Name])
	if n := versuche.Load(); n != 1 {
		t.Fatal("ein neuer Auftrag muss laufen:", n)
	}
}
