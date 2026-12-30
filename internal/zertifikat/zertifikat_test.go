package zertifikat

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

func TestFaellig(t *testing.T) {
	von := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, tage := range []int{90, 64, 45} {
		bis := von.AddDate(0, 0, tage)
		if Faellig(von, bis, von.AddDate(0, 0, tage*2/3-1)) || !Faellig(von, bis, von.AddDate(0, 0, tage*2/3+1)) {
			t.Error(tage)
		}
	}
}

func TestErsatz(t *testing.T) {
	v := &Verwalter{Ordner: t.TempDir(), Domain: "example.com"}
	a, err := v.Liefern(nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := v.Liefern(nil); a != b {
		t.Fatal("Ersatz muss gleich bleiben")
	}
}

func TestNamen(t *testing.T) {
	for web, soll := range map[string][]string{
		"":                      {"*.example.com"},
		"web.example.com":       {"*.example.com"},
		"web.innen.example.com": {"*.example.com", "web.innen.example.com"},
		"example.com":           {"*.example.com", "example.com"},
		"sicherung.example.org": {"*.example.com", "sicherung.example.org"},
	} {
		if ist := (&Verwalter{Domain: "example.com", WebName: web}).Namen(); !slices.Equal(ist, soll) {
			t.Error(web, ist)
		}
	}
}

func TestLadenAndererName(t *testing.T) {
	v := &Verwalter{Ordner: t.TempDir(), Domain: "example.com"}
	c, err := v.Liefern(nil)
	if err != nil {
		t.Fatal(err)
	}
	k, err := x509.MarshalPKCS8PrivateKey(c.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	for datei, b := range map[string]*pem.Block{v.kette(): {Type: "CERTIFICATE", Bytes: c.Certificate[0]}, v.schluessel(): {Type: "PRIVATE KEY", Bytes: k}} {
		if err := os.WriteFile(datei, pem.EncodeToMemory(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := v.Laden(); err != nil {
		t.Fatal(err)
	}
	n := &Verwalter{Ordner: v.Ordner, Domain: "example.com", WebName: "web.innen.example.com"}
	if _, err := n.Laden(); !errors.Is(err, ErrName) {
		t.Fatal("neuer Name braucht ein neues Zertifikat:", err)
	}
	if a, _ := n.Liefern(nil); !slices.Equal(a.Certificate[0], c.Certificate[0]) {
		t.Fatal("das bisherige Zertifikat muss im Einsatz bleiben")
	}
}
