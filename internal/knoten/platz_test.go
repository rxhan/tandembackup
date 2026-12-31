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
