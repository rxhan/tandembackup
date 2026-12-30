package agent

import (
	"context"
	"testing"
	"time"
)

func TestFaellig(t *testing.T) {
	j := time.Date(2027, 1, 10, 12, 0, 0, 0, time.Local)
	if f := faellig("20:00", j.Add(-time.Hour).Unix(), j); !f.After(j) {
		t.Error("nach Erfolg erst beim nächsten Termin fällig:", f)
	}
	if f := faellig("20:00", j.AddDate(0, 0, -3).Unix(), j); f.After(j) {
		t.Error("verpasster Termin muss sofort fällig sein:", f)
	}
	if f := faellig("08:00", 0, j); f.After(j) {
		t.Error("erste Sicherung sofort fällig:", f)
	}
}

func TestAuffaellig(t *testing.T) {
	j := time.Now()
	s := func(id string, d time.Duration) Snapshot { return Snapshot{ID: id, Time: j.Add(d)} }
	l := []Snapshot{s("gut", -time.Hour), s("zukunft", 240*time.Hour), s("rueckdatiert", -30*24*time.Hour), s("alt", -100*24*time.Hour), s("frei", 240*time.Hour)}
	ein := map[string]int64{"gut": j.Unix(), "zukunft": j.Unix(), "rueckdatiert": j.Unix(), "alt": j.Add(-100 * 24 * time.Hour).Unix()}
	x := auffaellig(l, ein, map[string]bool{"frei": true}, j)
	if len(x) != 2 || x[0].ID != "zukunft" || x[1].ID != "rueckdatiert" {
		t.Fatal(x)
	}
}

// Abnahmekriterium 11: Ein Node kann nur feste Aufgaben auslösen.
func TestAuftragNurFesteListe(t *testing.T) {
	a, err := Neu(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	a.z.RepoBereit, a.z.Bestaetigt = true, true
	for _, x := range []string{"", "befehl", "sicherung; id", "restore", "../sicherung", "plan", "SICHERUNG"} {
		if a.auftrag(context.Background(), x) {
			t.Errorf("%q angenommen", x)
		}
	}
}

func TestPlaene(t *testing.T) {
	a, err := Neu(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	gut := Plan{Name: "Fotos", Art: "dateien", Pfade: []string{t.TempDir()}, Zeit: "20:30"}
	if err := a.SetzePlaene([]Plan{gut}); err != nil {
		t.Fatal(err)
	}
	for n, f := range map[string]func(*Plan){
		"Name": func(p *Plan) { p.Name = "a/b" }, "Zeit": func(p *Plan) { p.Zeit = "25:00" }, "Pfad": func(p *Plan) { p.Pfade = []string{"relativ"} },
		"leer": func(p *Plan) { p.Pfade = nil }, "Art": func(p *Plan) { p.Art = "befehl" }, "Gast": func(p *Plan) { p.Art, p.Gaeste = "proxmox", []string{"--all"} },
	} {
		p := gut
		f(&p)
		if a.SetzePlaene([]Plan{p}) == nil {
			t.Error(n, "angenommen")
		}
	}
	if p := neuesPasswort(); len(p) != 39 || p == neuesPasswort() {
		t.Error(p)
	}
}
