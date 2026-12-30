// Package zertifikat holt und erneuert das Wildcard-Zertifikat mit acme.sh.
package zertifikat

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tandembackup/internal/dnsprov"
)

// Verwalter hält das aktuelle Zertifikat für den Webserver bereit.
type Verwalter struct {
	Ordner, Domain, Server string
	WebName                string // zusätzlicher Name der Oberfläche, darf leer sein
	DNSWarten              int
	Anbieter               dnsprov.Anbieter

	mu      sync.RWMutex
	aktuell *tls.Certificate
	ersatz  *tls.Certificate
}

// ErrName heißt: Es gibt ein Zertifikat, aber noch nicht für den Namen der Oberfläche.
var ErrName = errors.New("Das Zertifikat gilt noch nicht für die Adresse der Weboberfläche. Ein neues wird ausgestellt, das dauert einige Minuten")

func (v *Verwalter) kette() string      { return filepath.Join(v.Ordner, "kette.pem") }
func (v *Verwalter) schluessel() string { return filepath.Join(v.Ordner, "schluessel.pem") }

// Faellig meldet, ob nach zwei Dritteln der Laufzeit erneuert werden muss.
// Ein relativer Wert passt auch zu künftig kürzeren Laufzeiten.
func Faellig(von, bis, jetzt time.Time) bool {
	return jetzt.After(von.Add(bis.Sub(von) * 2 / 3))
}

// Einstellen übernimmt geänderte Zugangsdaten vor dem nächsten Erneuern.
func (v *Verwalter) Einstellen(domain, webName, server string, warten int, a dnsprov.Anbieter) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.Domain != domain {
		v.aktuell, v.ersatz = nil, nil
	}
	if v.WebName != webName {
		v.ersatz = nil
	}
	v.Domain, v.WebName, v.Server, v.DNSWarten, v.Anbieter = domain, webName, server, warten, a
}

// Namen listet, wofür das Zertifikat gilt. Ein Wildcard deckt genau eine Ebene
// unter der Domain ab; liegt die Oberfläche woanders, kommt ihr Name dazu.
func (v *Verwalter) Namen() []string {
	n := []string{"*." + v.Domain}
	if _, rest, _ := strings.Cut(v.WebName, "."); v.WebName != "" && rest != v.Domain {
		n = append(n, v.WebName)
	}
	return n
}

// Laden liest ein vorhandenes Zertifikat vom Datenträger.
func (v *Verwalter) Laden() (*x509.Certificate, error) {
	c, err := tls.LoadX509KeyPair(v.kette(), v.schluessel())
	if err != nil {
		return nil, err
	}
	if err := c.Leaf.VerifyHostname("pruefung." + v.Domain); err != nil {
		return nil, err
	}
	v.mu.Lock()
	v.aktuell = &c
	v.mu.Unlock()
	// Bis zum neuen Zertifikat bleibt das alte im Einsatz, für die Geräte gilt es weiter.
	if v.WebName != "" && c.Leaf.VerifyHostname(v.WebName) != nil {
		return nil, ErrName
	}
	return c.Leaf, nil
}

// Erneuern holt ein Zertifikat, falls keines da oder eines fällig ist.
func (v *Verwalter) Erneuern(ctx context.Context) (bool, error) {
	if blatt, err := v.Laden(); err == nil && !Faellig(blatt.NotBefore, blatt.NotAfter, time.Now()) {
		return false, nil
	}
	plugin, umgebung, ok := v.Anbieter.ACME()
	if !ok {
		return false, errors.New("Noch kein API-Key eingetragen.")
	}
	if err := os.MkdirAll(v.Ordner, 0o700); err != nil {
		return false, err
	}
	ctx, abbrechen := context.WithTimeout(ctx, 20*time.Minute)
	defer abbrechen()
	arg := []string{"--issue", "--force",
		"--home", "/opt/acme.sh", "--config-home", filepath.Join(v.Ordner, "acme"),
		"--dns", plugin, "--dnssleep", strconv.Itoa(v.DNSWarten),
		"--server", v.Server, "--keylength", "ec-256",
		"--fullchain-file", v.kette(), "--key-file", v.schluessel()}
	for _, n := range v.Namen() {
		arg = append(arg, "-d", n)
	}
	cmd := exec.CommandContext(ctx, "/opt/acme.sh/acme.sh", arg...) //nolint:gosec // feste Argumente, geprüfte Namen
	cmd.Env = append(os.Environ(), umgebung...)
	// Die Ausgabe landet nur in einer Datei, nicht im Container-Log.
	aus, err := os.OpenFile(filepath.Join(v.Ordner, "acme-ausgabe.txt"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return false, err
	}
	defer aus.Close()
	cmd.Stdout, cmd.Stderr = aus, aus
	if err := cmd.Run(); err != nil {
		return false, fmt.Errorf("Zertifikat nicht ausgestellt (%w). Details in %s", err, aus.Name())
	}
	_, err = v.Laden()
	return err == nil, err
}

// Liefern ist für tls.Config.GetCertificate. Ohne echtes Zertifikat dient ein
// selbst erstelltes nur zur Überbrückung.
func (v *Verwalter) Liefern(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	v.mu.RLock()
	c := v.aktuell
	v.mu.RUnlock()
	if c != nil {
		return c, nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ersatz == nil {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		t := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TandemBackup vorläufig"},
			DNSNames: append(v.Namen(), "localhost"), NotBefore: time.Unix(0, 0), NotAfter: time.Now().AddDate(1, 0, 0)}
		der, err := x509.CreateCertificate(rand.Reader, t, t, &k.PublicKey, k)
		if err != nil {
			return nil, err
		}
		v.ersatz = &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
	}
	return v.ersatz, nil
}
