package knoten

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tandembackup/internal/config"
	"tandembackup/internal/lager"
)

func TestOhneIndex(t *testing.T) {
	o, jetzt := t.TempDir(), time.Now()
	lege := func(typ, n string, alter time.Duration) string {
		n = strings.Repeat(n, 64)
		p := lager.Pfad(o, typ, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, jetzt.Add(-alter), jetzt.Add(-alter)); err != nil {
			t.Fatal(err)
		}
		return n
	}
	index := map[string]int64{lege("index", "a", 5*time.Hour): 1, lege("index", "b", 3*time.Hour): 1}
	for _, x := range []struct {
		name, datei string
		alter       time.Duration
		wartet      bool
	}{
		{"vor dem jüngsten Index", "1", 4 * time.Hour, false},
		{"gleich alt wie der Index", "2", 3 * time.Hour, false},
		{"Rest eines Abbruchs", "3", time.Hour, true},
		{"Uhr stand falsch", "4", -time.Hour, false},
	} {
		if ohneIndex(o, lege("data", x.datei, x.alter), index, jetzt) != x.wartet {
			t.Error(x.name)
		}
	}
	if ohneIndex(o, strings.Repeat("3", 64), index, jetzt.Add(24*time.Hour)) {
		t.Error("nach einem Tag muss auch der Rest übertragen werden")
	}
	if !ohneIndex(o, strings.Repeat("1", 64), nil, jetzt) {
		t.Error("ohne jeden Index gibt es noch nichts zu übertragen")
	}
}

func TestVolleAmpel(t *testing.T) {
	k := neuerKnoten(t)
	i := lager.Info{Eingerichtet: true, Gesamt: 14e9, Frei: lager.Reserve + 100e6}
	if farbe, text := k.ampel(config.Einstellungen{}, nil, nil, i, time.Now()); farbe != "rot" || !strings.Contains(text, "voll") {
		t.Error(farbe, text)
	}
	i.Frei = 10e9
	if _, text := k.ampel(config.Einstellungen{}, nil, nil, i, time.Now()); strings.Contains(text, "voll") {
		t.Error(text)
	}
}

// Verschwindet die Kopie beim Partner, darf die Oberfläche sie nicht weiter anzeigen.
func TestKopieBeimPartnerVerloren(t *testing.T) {
	k := neuerKnoten(t)
	z, err := k.geraetAnlegen(t.Context(), "", "pc", "linux")
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range []string{"a", "b", "c"} {
		if _, err := k.DB.Exec("INSERT INTO snapshots(id,repo,geraet,zeit) VALUES(?,?,?,?)", s, z.Repo, z.ID, 100+i); err != nil {
			t.Fatal(err)
		}
	}
	soll := func(was string, zeit int64, warnungen int) {
		t.Helper()
		g, err := k.DB.Geraet(t.Context(), z.ID)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		_ = k.DB.QueryRow("SELECT COUNT(*) FROM ereignisse WHERE stufe='warnung'").Scan(&n)
		if g.BeimPartner != zeit || n != warnungen {
			t.Errorf("%s: beim Partner %d statt %d, %d Warnungen statt %d", was, g.BeimPartner, zeit, n, warnungen)
		}
	}
	schritt := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	schritt(k.verloren(z.Repo, []string{"a", "b", "c"}))
	soll("erste Übertragung ist kein Verlust", 0, 0)
	schritt(k.gespiegelt(z.Repo, map[string]int64{"a": 1, "b": 1}))
	schritt(k.verloren(z.Repo, []string{"c"}))
	soll("nur der neue Stand fehlt", 101, 0)
	schritt(k.verloren(z.Repo, []string{"b", "c"}))
	soll("ein alter Stand fehlt", 100, 1)
	schritt(k.verloren(z.Repo, []string{"a", "b", "c"}))
	soll("alles fehlt, gleiche Meldung nur einmal je Stunde", 0, 1)
	schritt(k.verloren(z.Repo, []string{"a", "b", "c"}))
	soll("nicht noch einmal warnen", 0, 1)
	schritt(k.gespiegelt(z.Repo, map[string]int64{"a": 1, "b": 1, "c": 1}))
	soll("neu übertragen", 102, 1)
}
