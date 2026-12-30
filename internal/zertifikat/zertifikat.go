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
	"sync"
	"time"

	"bruderbackup/internal/dnsprov"
)

// Verwalter hält das aktuelle Zertifikat für den Webserver bereit.
type Verwalter struct {
	Ordner, Domain, Server string
	DNSWarten              int
	Anbieter               dnsprov.Anbieter

	mu      sync.RWMutex
	aktuell *tls.Certificate
	ersatz  *tls.Certificate
}

func (v *Verwalter) kette() string      { return filepath.Join(v.Ordner, "kette.pem") }
func (v *Verwalter) schluessel() string { return filepath.Join(v.Ordner, "schluessel.pem") }

// Faellig meldet, ob nach zwei Dritteln der Laufzeit erneuert werden muss.
// Ein relativer Wert passt auch zu künftig kürzeren Laufzeiten.
func Faellig(von, bis, jetzt time.Time) bool {
	return jetzt.After(von.Add(bis.Sub(von) * 2 / 3))
}

// Einstellen übernimmt geänderte Zugangsdaten vor dem nächsten Erneuern.
func (v *Verwalter) Einstellen(domain, server string, warten int, a dnsprov.Anbieter) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.Domain != domain {
		v.aktuell, v.ersatz = nil, nil
	}
	v.Domain, v.Server, v.DNSWarten, v.Anbieter = domain, server, warten, a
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
	return c.Leaf, nil
}

// Erneuern holt ein Zertifikat, falls keines da oder eines fällig ist.
func (v *Verwalter) Erneuern(ctx context.Context) (bool, error) {
	if blatt, err := v.Laden(); err == nil && !Faellig(blatt.NotBefore, blatt.NotAfter, time.Now()) {
		return false, nil
	}
	plugin, umgebung, ok := v.Anbieter.ACME()
	if !ok {
		return false, errors.New("IONOS-API-Key ist nicht eingetragen (BB_IONOS_PREFIX, BB_IONOS_SECRET)")
	}
	if err := os.MkdirAll(v.Ordner, 0o700); err != nil {
		return false, err
	}
	ctx, abbrechen := context.WithTimeout(ctx, 20*time.Minute)
	defer abbrechen()
	cmd := exec.CommandContext(ctx, "/opt/acme.sh/acme.sh", "--issue", "--force", //nolint:gosec // feste Argumente, geprüfte Domain
		"--home", "/opt/acme.sh", "--config-home", filepath.Join(v.Ordner, "acme"),
		"--dns", plugin, "--dnssleep", strconv.Itoa(v.DNSWarten),
		"--server", v.Server, "--keylength", "ec-256", "-d", "*."+v.Domain,
		"--fullchain-file", v.kette(), "--key-file", v.schluessel())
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
		t := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "BruderBackup vorläufig"},
			DNSNames: []string{"*." + v.Domain, "localhost"}, NotBefore: time.Unix(0, 0), NotAfter: time.Now().AddDate(1, 0, 0)}
		der, err := x509.CreateCertificate(rand.Reader, t, t, &k.PublicKey, k)
		if err != nil {
			return nil, err
		}
		v.ersatz = &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
	}
	return v.ersatz, nil
}
