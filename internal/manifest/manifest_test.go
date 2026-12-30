package manifest

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
)

func TestSignatur(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	k := base64.StdEncoding.EncodeToString(pub)
	n := strings.Repeat("a", 64)
	s, err := Signieren(Liste{"repo", 5, map[string][]string{"data": {n}}}, priv)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pruefen(k, "repo", 5); err != nil {
		t.Fatal(err)
	}
	pub2, priv2, _ := ed25519.GenerateKey(nil)
	falsch, _ := Signieren(Liste{"repo", 5, nil}, priv2)
	boese, _ := Signieren(Liste{"repo", 5, map[string][]string{"data": {"../../config"}}}, priv)
	keys, _ := Signieren(Liste{"repo", 5, map[string][]string{"keys": {n}}}, priv)
	geaendert := s
	geaendert.Liste = append([]byte(" "), s.Liste...)
	for name, f := range map[string]func() error{
		"fremder Schlüssel": func() error { _, e := falsch.Pruefen(k, "repo", 0); return e },
		"kein Schlüssel":    func() error { _, e := s.Pruefen("", "repo", 0); return e },
		"anderes Repo":      func() error { _, e := s.Pruefen(k, "x", 0); return e },
		"veraltet":          func() error { _, e := s.Pruefen(k, "repo", 6); return e },
		"Pfad":              func() error { _, e := boese.Pruefen(k, "repo", 0); return e },
		"keys":              func() error { _, e := keys.Pruefen(k, "repo", 0); return e },
		"verändert":         func() error { _, e := geaendert.Pruefen(k, "repo", 0); return e },
	} {
		if f() == nil {
			t.Error(name, "angenommen")
		}
	}
	if Pruefcode(k) == Pruefcode(base64.StdEncoding.EncodeToString(pub2)) || len(Pruefcode(k)) != 11 {
		t.Error("Prüfcode")
	}
}
