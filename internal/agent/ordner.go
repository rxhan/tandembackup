package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func gleicherPfad(a, b string) bool {
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

// Umfasst nennt den Ordner aus l, in dem p schon enthalten ist. Gleiche Ordner
// zählen mit. Leer: Es gibt keinen.
func Umfasst(l []string, p string) string {
	for q := filepath.Clean(p); ; q = filepath.Dir(q) {
		if i := slices.IndexFunc(l, func(x string) bool { return gleicherPfad(filepath.Clean(x), q) }); i >= 0 {
			return l[i]
		}
		if filepath.Dir(q) == q {
			return ""
		}
	}
}

// Linkziel löst p auf, wenn p selbst ein symbolischer Link ist. Sonst leer.
func Linkziel(p string) string {
	p = filepath.Clean(p) // mit „/“ am Ende sähe Lstat schon das Ziel
	if i, err := os.Lstat(p); err != nil || i.Mode()&os.ModeSymlink == 0 {
		return ""
	}
	z, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	return z
}

// ohneDoppelte vereinheitlicht die Schreibweise und behält die Reihenfolge.
func ohneDoppelte(l []string) []string {
	var out []string
	for _, p := range l {
		p = filepath.Clean(p)
		if !slices.ContainsFunc(out, func(x string) bool { return gleicherPfad(x, p) }) {
			out = append(out, p)
		}
	}
	return out
}

type auswahl struct {
	da, fehlt, ausschluesse []string
	links                   map[string]string // Link → Ziel
}

// waehleOrdner bereitet die Ordner eines Plans für restic vor. Von einem Link
// sichert restic nur den Verweis, deshalb kommt sein Ziel dazu. Aufgelöst wird bei
// jedem Lauf, denn ein Link kann morgen auf einen anderen Ordner zeigen.
func waehleOrdner(pfade, ausschluesse []string) auswahl {
	w := auswahl{links: map[string]string{}}
	for _, x := range ausschluesse {
		if x = strings.TrimSpace(x); x != "" {
			w.ausschluesse = append(w.ausschluesse, x)
		}
	}
	eigene := len(w.ausschluesse)
	for _, p := range ohneDoppelte(pfade) {
		if _, err := os.Stat(p); err != nil {
			w.fehlt = append(w.fehlt, p)
			continue
		}
		w.da = append(w.da, p)
		z := Linkziel(p)
		if z == "" {
			continue
		}
		w.links[p] = z
		w.da = append(w.da, z)
		for _, x := range w.ausschluesse[:eigene] { // „LINK/cache“ muss auch am Ziel gelten
			if rest, ok := strings.CutPrefix(x, p+string(filepath.Separator)); ok {
				w.ausschluesse = append(w.ausschluesse, filepath.Join(z, rest))
			}
		}
	}
	w.da = ohneDoppelte(w.da)
	return w
}
