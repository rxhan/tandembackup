package herkunft

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
)

// Der echte Nachweis des Releases 0.1.0-beta.1 und die Summe seines Windows-Pakets.
const setup = "0b1ae399b9005dfa23bf01edeb8cf7fe57e1849b530f5494e57ca6d66be1c71a"

func jeder(string, string) bool { return true }

func echt(t *testing.T) (nachweis, summe []byte) {
	t.Helper()
	b, err := os.ReadFile("testdata/v0.1.0-beta.1.sigstore.json")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := hex.DecodeString(setup)
	return b, s
}

func TestEchtesRelease(t *testing.T) {
	b, s := echt(t)
	v, err := Pruefen(b, s, func(n, v string) bool { return n == "tandembackup-agent-setup.exe" && v == "0.1.0-beta.1" })
	if err != nil || v != "0.1.0-beta.1" {
		t.Fatal(v, err)
	}
}

func TestFalschesPaketAbgelehnt(t *testing.T) {
	b, s := echt(t)
	fremd := bytes.Clone(s)
	fremd[0] ^= 1
	if _, err := Pruefen(b, fremd, jeder); err == nil {
		t.Error("veränderte Datei angenommen")
	}
	if _, err := Pruefen(b, s, func(n, _ string) bool { return n == "tandembackup-agent_0.1.0-beta.1_amd64.deb" }); err == nil {
		t.Error("Paket für ein anderes System angenommen")
	}
	for _, x := range [][]byte{nil, []byte("{}"), []byte("kein json"), b[:len(b)/2]} {
		if _, err := Pruefen(x, s, jeder); err == nil {
			t.Error("kaputter Nachweis angenommen")
		}
	}
}

// Wer den Inhalt des Nachweises austauscht, scheitert an der Signatur.
func TestVeraenderterNachweis(t *testing.T) {
	b, s := echt(t)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	e := m["dsseEnvelope"].(map[string]any)
	p := e["payload"].(string)
	e["payload"] = "AAAA" + p[4:]
	x, _ := json.Marshal(m)
	if _, err := Pruefen(x, s, jeder); err == nil {
		t.Error("veränderter Inhalt angenommen")
	}
	e["payload"] = p
	delete(m["verificationMaterial"].(map[string]any), "tlogEntries")
	x, _ = json.Marshal(m)
	if _, err := Pruefen(x, s, jeder); err == nil {
		t.Error("ohne Transparenzprotokoll angenommen")
	}
}

// Eine nachgemachte Zertifizierungsstelle und fremde Abläufe scheitern.
func TestFremdeAussteller(t *testing.T) {
	v, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	_, s := echt(t)
	inhalt := []byte(`{"_type":"https://in-toto.io/Statement/v1","subject":[{"name":"tandembackup-agent-setup.exe","digest":{"sha256":"` + setup + `"}}],"predicateType":"` + slsa + `","predicate":{}}`)
	eigen, err := root.NewTrustedRootFromJSON(wurzel)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []struct {
		name, id, aussteller string
		r                    root.TrustedMaterial
		grund                string
	}{
		{"nachgemachte Zertifizierungsstelle", ablauf + "9.9.9", issuer, eigen, "transparency log"},
		{"fremdes Repository", "https://github.com/fremd/tandembackup/.github/workflows/release.yml@refs/tags/v9.9.9", issuer, v, "identit"},
		{"ähnlicher Name", "https://github.com/rxhan/tandembackup-x/.github/workflows/release.yml@refs/tags/v9.9.9", issuer, v, "identit"},
		{"anderer Ablauf", projekt + "/.github/workflows/ci.yml@refs/tags/v9.9.9", issuer, v, "identit"},
		{"Branch statt Tag", projekt + "/.github/workflows/release.yml@refs/heads/main", issuer, v, "identit"},
		{"anderer Aussteller", ablauf + "9.9.9", "https://accounts.example.com", v, "identit"},
		{"ohne Angaben zum Ablauf", ablauf + "9.9.9", issuer, v, "stammt nicht"},
	} {
		e, err := v.Attest(f.id, f.aussteller, inhalt)
		if err != nil {
			t.Fatal(err)
		}
		_, err = pruefeEntitaet(f.r, e, s, jeder) // ohne Zertifikatsprotokoll, das führt die Test-Stelle nicht
		if err == nil {
			t.Errorf("%s: angenommen", f.name)
		} else if !strings.Contains(err.Error(), f.grund) {
			t.Errorf("%s: falscher Grund: %v", f.name, err)
		}
	}
}

func TestNeuer(t *testing.T) {
	for _, x := range []struct {
		a, b string
		soll bool
	}{{"0.1.0-beta.2", "0.1.0-beta.1", true}, {"0.1.0", "0.1.0-beta.9", true}, {"0.1.0-beta.10", "0.1.0-beta.9", true}, {"0.1.0", "0.1.0", false}, {"0.0.9", "0.1.0", false}, {"0.1.0-beta.1", "0.0.7-lokal", true}, {"0.1.0", "dev", true}, {"", "dev", false}, {"x", "0.1.0", false}} {
		if Neuer(x.a, x.b) != x.soll {
			t.Error(x)
		}
	}
}
