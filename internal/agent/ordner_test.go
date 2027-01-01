package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestUmfasst(t *testing.T) {
	l := []string{"/home/", "/etc"}
	for p, soll := range map[string]string{"/home": "/home/", "/home/a/b": "/home/", "/etc/": "/etc", "/homes": "", "/": "", "/var": ""} {
		if ist := Umfasst(l, p); ist != soll {
			t.Errorf("%s: %q statt %q", p, ist, soll)
		}
	}
	if Umfasst([]string{"/"}, "/home") != "/" {
		t.Error("Wurzel umfasst alles")
	}
}

func TestPlanOhneDoppelteOrdner(t *testing.T) {
	a, err := Neu(t.TempDir(), "1")
	if err != nil {
		t.Fatal(err)
	}
	o := t.TempDir()
	if err := a.SetzePlaene([]Plan{{Name: "A", Art: "dateien", Zeit: "20:00", Pfade: []string{o, o + "/", o + "/b/..", o + "/b", o}}}); err != nil {
		t.Fatal(err)
	}
	if p := a.lies().Plaene[0].Pfade; !slices.Equal(p, []string{o, filepath.Join(o, "b")}) {
		t.Error(p)
	}
}

func TestWaehleOrdner(t *testing.T) {
	o, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	j := func(n string) string { return filepath.Join(o, n) }
	for _, n := range []string{"ziel", "neu", "normal"} {
		if err := os.Mkdir(j(n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for n, z := range map[string]string{"link": "ziel", "kette": "link", "leer": "gibtsnicht"} {
		if err := os.Symlink(z, j(n)); err != nil {
			t.Skip("keine Links möglich:", err)
		}
	}
	w := waehleOrdner([]string{j("normal"), j("link") + "/", j("kette"), j("leer"), j("ziel")}, []string{"*.tmp", " ", j("link") + "/cache", j("linker") + "/x"})
	if soll := []string{j("normal"), j("link"), j("ziel"), j("kette")}; !slices.Equal(w.da, soll) {
		t.Errorf("da %v statt %v", w.da, soll)
	}
	if !slices.Equal(w.fehlt, []string{j("leer")}) || len(w.links) != 2 || w.links[j("kette")] != j("ziel") {
		t.Errorf("fehlt %v, Links %v", w.fehlt, w.links)
	}
	if soll := []string{"*.tmp", j("link") + "/cache", j("linker") + "/x", j("ziel/cache")}; !slices.Equal(w.ausschluesse, soll) {
		t.Errorf("Ausschlüsse %v statt %v", w.ausschluesse, soll)
	}
	// Der Link zeigt später woanders hin: Der nächste Lauf folgt ihm.
	if err := os.Remove(j("link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("neu", j("link")); err != nil {
		t.Fatal(err)
	}
	if w = waehleOrdner([]string{j("link")}, nil); !slices.Equal(w.da, []string{j("link"), j("neu")}) {
		t.Error(w.da)
	}
}
