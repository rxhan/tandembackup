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
	v := &Verwalter{Ordner: t.TempDir(), Name: "web.example.com"}
	a, err := v.Liefern(nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := v.Liefern(nil); a != b {
		t.Fatal("Ersatz muss gleich bleiben")
	}
}

func TestLadenNurGenauerName(t *testing.T) {
	ablegen := func(v *Verwalter) []byte {
		t.Helper()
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
		return c.Certificate[0]
	}
	v := &Verwalter{Ordner: t.TempDir(), Name: "web.example.com"}
	ablegen(v)
	if _, err := v.Laden(); err != nil {
		t.Fatal(err)
	}
	for _, alt := range []string{"*.example.com", "node.example.com"} {
		w := &Verwalter{Ordner: t.TempDir(), Name: alt}
		roh := ablegen(w)
		n := &Verwalter{Ordner: w.Ordner, Name: "web.example.com"}
		if _, err := n.Laden(); !errors.Is(err, ErrName) {
			t.Fatal(alt, "gilt nicht genau für den Namen:", err)
		}
		if a, _ := n.Liefern(nil); !slices.Equal(a.Certificate[0], roh) {
			t.Fatal("bis zum neuen Zertifikat muss das alte im Einsatz bleiben")
		}
	}
}
