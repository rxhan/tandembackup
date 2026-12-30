// node ist der Haupt-Container: Weboberfläche, DNS-Abgleich und Zertifikate.
// Er läuft ohne Root-Rechte und ohne Capabilities.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"bruderbackup/internal/adresse"
	"bruderbackup/internal/aufloesen"
	"bruderbackup/internal/config"
	"bruderbackup/internal/diagnose"
	"bruderbackup/internal/dnsprov"
	"bruderbackup/internal/netzapi"
	"bruderbackup/internal/zeit"
	"bruderbackup/internal/zertifikat"
)

// version setzt der Build.
var version = "dev"

const ordner = "/config"

func schlafe(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// meldung loggt nur Änderungen, damit SD-Karte und Log ruhig bleiben.
type meldung struct{ zuletzt string }

func (m *meldung) zeige(text string) {
	if text != m.zuletzt && text != "" {
		slog.Warn(text)
	}
	m.zuletzt = text
}

func gegenstelle(ctx context.Context, c config.Node, r *aufloesen.Aufloeser) {
	var m meldung
	for ok := c.PeerHost != ""; ok; ok = schlafe(ctx, c.DNSAbstand) {
		l, err := r.AAAA(ctx, c.PeerHost)
		var a netip.Addr
		if err == nil {
			a, err = adresse.Gegenstelle(l)
		}
		if err == nil {
			err = netzapi.Setzen(ctx, a)
		}
		if err != nil {
			m.zeige("Adresse der Gegenstelle nicht übernommen, die bisherige gilt weiter: " + err.Error())
		} else {
			m.zeige("")
		}
	}
}

func dyndns(ctx context.Context, c config.Node, r *aufloesen.Aufloeser, p dnsprov.Anbieter, lanIf string) {
	var m, hinweis meldung
	var w dnsprov.Waechter
	for ok := true; ok; ok = schlafe(ctx, c.DNSAbstand) {
		var ziel netip.Addr
		if s, err := netzapi.Lesen(ctx); err == nil {
			ziel = s.Gegenstelle
		}
		eigene, warnung, err := adresse.Eigene(lanIf, ziel)
		hinweis.zeige(warnung)
		if err != nil {
			m.zeige("DynDNS: " + err.Error())
			continue
		}
		l, dnsErr := r.AAAA(ctx, c.Hostname)
		if !w.Melden(eigene, l, dnsErr, time.Now()) {
			continue
		}
		if err := p.SetzeAAAA(ctx, eigene); err != nil {
			m.zeige("DynDNS: " + err.Error())
			continue
		}
		m.zeige("")
		w.Gemeldet(eigene, time.Now())
		slog.Info("DNS-Eintrag aktualisiert", "adresse", eigene)
	}
}

func zertifikate(ctx context.Context, z *zertifikat.Verwalter) {
	for {
		neu, err := z.Erneuern(ctx)
		pause := 12 * time.Hour
		if err != nil {
			slog.Warn("Zertifikat", "fehler", err)
			pause = time.Hour // schont die Limits von Let's Encrypt
		} else if neu {
			slog.Info("Zertifikat ausgestellt")
		}
		if !schlafe(ctx, pause) {
			return
		}
	}
}

func frei(pfad string) uint64 {
	var s syscall.Statfs_t
	if syscall.Statfs(pfad, &s) != nil {
		return 0
	}
	return s.Bavail * uint64(s.Bsize) //nolint:gosec // Blockgröße ist positiv
}

func statusAPI(ctx context.Context, c config.Node) {
	m := http.NewServeMux()
	m.HandleFunc("GET /v1/status", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(diagnose.Status{API: 1, Version: version, Frei: frei(ordner)})
	})
	m.HandleFunc("GET /v1/probe", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, diagnose.ProbeGroesse))
	})
	adr := net.JoinHostPort(c.Tunnel.String(), strconv.Itoa(int(c.StatusPort)))
	for ok := true; ok; ok = schlafe(ctx, 3*time.Second) {
		// Die Tunneladresse verschwindet, wenn netz neu startet; danach neu binden.
		srv := &http.Server{Addr: adr, Handler: m, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
		if err := srv.ListenAndServe(); err != nil {
			slog.Debug("Status-API", "fehler", err)
		}
	}
}

func start() error {
	c, err := config.LadeNode()
	if err != nil {
		return fmt.Errorf("Einstellungen fehlerhaft:\n%w", err)
	}
	ctx, halt := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer halt()

	// Erst wenn die Sperre steht, darf ein Port geöffnet werden.
	var n netzapi.Status
	for {
		if n, err = netzapi.Lesen(ctx); err == nil && n.FirewallOk {
			break
		}
		slog.Info("warte auf den Netzwerk-Container")
		if !schlafe(ctx, 2*time.Second) {
			return nil
		}
	}
	if !zeit.Warten(ctx, 5*time.Minute) {
		slog.Warn("Abgleich der Uhrzeit nicht bestätigt, fahre trotzdem fort")
	}

	p := dnsprov.Ionos{UpdateURL: c.DynDNSURL, Prefix: c.IonosPrefix, Secret: c.IonosSecret}
	z := &zertifikat.Verwalter{Ordner: ordner + "/tls", Domain: c.Domain, Server: c.ACMEServer, DNSWarten: c.DNSWarten, Anbieter: p}
	r := aufloesen.Neu()
	go gegenstelle(ctx, c, r)
	go dyndns(ctx, c, r, p, n.LanIf)
	go zertifikate(ctx, z)
	go statusAPI(ctx, c)

	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, "BruderBackup läuft. Die Weboberfläche folgt in Phase 3.")
	})
	srv := &http.Server{Addr: ":" + strconv.Itoa(int(c.WebPort)), Handler: m, ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: z.Liefern}}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	slog.Info("bereit", "version", version, "port", c.WebPort)
	if err := srv.ListenAndServeTLS("", ""); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func gesund() error {
	c, err := config.LadeNode()
	if err != nil {
		return err
	}
	// Nur Lebenszeichen auf localhost, deshalb ohne Zertifikatsprüfung.
	cl := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec
	r, err := cl.Get("https://127.0.0.1:" + strconv.Itoa(int(c.WebPort)) + "/healthz")
	if err != nil {
		return err
	}
	return r.Body.Close()
}

func pruefe() error {
	c, err := config.LadeNode()
	if err != nil {
		return fmt.Errorf("Einstellungen fehlerhaft:\n%w", err)
	}
	z := &zertifikat.Verwalter{Ordner: ordner + "/tls", Domain: c.Domain}
	schlecht := 0
	for _, b := range diagnose.Lauf(context.Background(), c, z) {
		fmt.Printf("[%s] %s: %s\n", b.Stufe, b.Name, b.Text)
		if b.Stufe == diagnose.Fehler {
			schlecht++
		}
	}
	if schlecht > 0 {
		return fmt.Errorf("%d Problem(e) gefunden", schlecht)
	}
	return nil
}

func main() {
	befehl := ""
	if len(os.Args) > 1 {
		befehl = os.Args[1]
	}
	var err error
	switch befehl {
	case "":
		err = start()
	case "gesund":
		err = gesund()
	case "diagnose":
		err = pruefe()
	case "version":
		fmt.Println(version)
	default:
		err = errors.New("Aufruf: node [diagnose|gesund|version]")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "FEHLER:", err)
		os.Exit(1)
	}
}
