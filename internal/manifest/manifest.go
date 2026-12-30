// Package manifest ist die signierte Löschliste des Verwaltungsgeräts.
package manifest

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

var dateiRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Liste nennt die Dateien, die beim Partner gelöscht werden dürfen.
type Liste struct {
	Repo    string              `json:"repo"`
	Nr      int64               `json:"nr"` // Unix-Zeit in ms, muss steigen
	Dateien map[string][]string `json:"dateien"`
}

// Signiert enthält die Liste als Rohtext, damit die Signatur eindeutig ist.
type Signiert struct {
	Liste    []byte `json:"liste"`
	Signatur []byte `json:"signatur"`
}

const kontext = "tandembackup-loeschliste-v1\n"

// Signieren erzeugt die signierte Liste.
func Signieren(l Liste, k ed25519.PrivateKey) (Signiert, error) {
	b, err := json.Marshal(l)
	return Signiert{b, ed25519.Sign(k, append([]byte(kontext), b...))}, err
}

// Pruefen prüft Signatur, Repository, Reihenfolge und Dateinamen. Dieselbe
// Nummer ist erneut erlaubt, damit ein abgebrochener Lauf fortgesetzt werden kann.
func (s Signiert) Pruefen(schluessel, repo string, letzte int64) (Liste, error) {
	var l Liste
	k, err := base64.StdEncoding.DecodeString(schluessel)
	if err != nil || len(k) != ed25519.PublicKeySize {
		return l, errors.New("kein bestätigter Schlüssel des Verwaltungsgeräts")
	}
	if !ed25519.Verify(k, append([]byte(kontext), s.Liste...), s.Signatur) {
		return l, errors.New("Signatur der Löschliste ist ungültig")
	}
	if err := json.Unmarshal(s.Liste, &l); err != nil {
		return l, err
	}
	if l.Repo != repo || l.Nr < letzte {
		return l, errors.New("Löschliste gehört zu einem anderen Repository oder ist veraltet")
	}
	for typ, namen := range l.Dateien {
		if typ != "snapshots" && typ != "index" && typ != "data" {
			return l, fmt.Errorf("Löschliste enthält den unzulässigen Bereich %q", typ)
		}
		for _, n := range namen {
			if !dateiRE.MatchString(n) {
				return l, errors.New("Löschliste enthält einen ungültigen Dateinamen")
			}
		}
	}
	return l, nil
}

// Pruefcode ist die kurze Form eines Schlüssels zum Vorlesen am Telefon.
func Pruefcode(schluessel string) string {
	h := sha256.Sum256([]byte("pruefcode\n" + schluessel))
	n := (uint64(h[0])<<32 | uint64(h[1])<<24 | uint64(h[2])<<16 | uint64(h[3])<<8 | uint64(h[4])) % 1e10
	return fmt.Sprintf("%05d-%05d", n/1e5, n%1e5)
}
