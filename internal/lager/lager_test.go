package lager

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func neu(t *testing.T) (Lager, string, string) {
	l := Lager{t.TempDir()}
	if !errors.Is(l.Bereit(), ErrFehlt) {
		t.Fatal("ohne Kennung darf nicht geschrieben werden")
	}
	if err := l.Einrichten(); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte("inhalt"))
	name := hex.EncodeToString(h[:])
	repo := l.Repo("eigene", "abcdefgh12345678")
	p := Pfad(repo, "data", name)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, []byte("inhalt"), 0o600)
	_ = os.WriteFile(filepath.Join(repo, "config"), []byte("c"), 0o600)
	return l, repo, name
}

func TestRueckfall(t *testing.T) {
	l, repo, name := neu(t)
	t0 := time.Now()
	if err := l.Festhalten("eigene", "abcdefgh12345678", t0); err != nil {
		t.Fatal(err)
	}
	b, _ := l.Belegung()
	if b["eigene"] != 7 || b["rueckfall"] != 0 {
		t.Fatal("Hardlinks dürfen nicht doppelt zählen", b)
	}
	_ = os.Remove(Pfad(repo, "data", name))
	if b, _ = l.Belegung(); b["rueckfall"] != 6 {
		t.Fatal(b)
	}
	stand, _ := filepath.Glob(filepath.Join(l.Wurzel, "rueckfall", "*", "*"))
	if ok, err := Pruefsumme(Pfad(stand[0], "data", name)); !ok || err != nil {
		t.Fatal("Rückfallstand unvollständig", err)
	}
	_ = l.Ausmisten(14, t0.Add(13*24*time.Hour))
	if s, _ := filepath.Glob(filepath.Join(l.Wurzel, "rueckfall", "*", "*")); len(s) != 1 {
		t.Fatal("zu früh gelöscht")
	}
	_ = l.Ausmisten(14, t0.Add(15*24*time.Hour))
	if s, _ := filepath.Glob(filepath.Join(l.Wurzel, "rueckfall", "*", "*")); len(s) != 0 {
		t.Fatal("nicht gelöscht")
	}
}

func TestErsetzen(t *testing.T) {
	_, repo, name := neu(t)
	p := Pfad(repo, "data", name)
	_ = os.WriteFile(p, []byte("kaputt"), 0o600)
	if ok, _ := Pruefsumme(p); ok {
		t.Fatal("Schaden nicht erkannt")
	}
	if Ersetzen(p, bytes.NewReader([]byte("falsch"))) == nil {
		t.Fatal("falscher Inhalt angenommen")
	}
	if err := Ersetzen(p, bytes.NewReader([]byte("inhalt"))); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Pruefsumme(p); !ok {
		t.Fatal("nicht repariert")
	}
}
