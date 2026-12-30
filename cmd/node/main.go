// node ist der Haupt-Container: Annahme der Sicherungen, Weiterleitung,
// Weboberfläche. Er läuft ohne Root-Rechte und ohne Capabilities.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tandembackup/internal/config"
	"tandembackup/internal/db"
	"tandembackup/internal/diagnose"
	"tandembackup/internal/knoten"
	"tandembackup/internal/lager"
	"tandembackup/internal/netzapi"
	"tandembackup/internal/zeit"
	"tandembackup/internal/zertifikat"
	"tandembackup/web"
)

// version setzt der Build.
var version = "dev"

const (
	ordner   = "/config"
	speicher = "/daten"
	socket   = "/tmp/admin/s" // Ordner mit 0700
)

func statusAPI(ctx context.Context, k *knoten.Knoten) {
	h := k.GastAPI()
	for ctx.Err() == nil {
		// Die Tunneladresse kann sich ändern oder mit netz verschwinden.
		if a := k.E().Tunnel; a != "" {
			srv := &http.Server{Addr: net.JoinHostPort(a, strconv.Itoa(netzapi.StatusPort)), Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
			fertig := make(chan struct{})
			go func() { _ = srv.ListenAndServe(); close(fertig) }()
			for lauf := true; lauf; {
				select {
				case <-fertig:
					lauf = false
				case <-ctx.Done():
					_ = srv.Close()
				case <-time.After(3 * time.Second):
					if k.E().Tunnel != a {
						_ = srv.Close()
					}
				}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

func start() error {
	// Gilt für den ganzen Prozess samt rest-server. Deshalb nur hier setzen, nie
	// zwischendurch: Ein gleichzeitig gestarteter Kindprozess würde sie erben.
	syscall.Umask(0o077)
	port, err := config.Port("TB_WEB_PORT", 8443)
	if err != nil {
		return err
	}
	ctx, halt := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer halt()

	// Erst wenn die Sperre steht, darf ein Port geöffnet werden.
	var n netzapi.Status
	for i := 0; ; i++ {
		if n, err = netzapi.Lesen(ctx); err == nil && n.FirewallOk {
			break
		}
		if i%10 == 0 {
			slog.Info("warte auf den Netzwerk-Container")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
	if !zeit.Warten(ctx, 5*time.Minute) {
		slog.Warn("Abgleich der Uhrzeit nicht bestätigt, fahre trotzdem fort")
	}
	k, err := knoten.Neu(ordner, speicher, version, n.LanIf, port)
	if err != nil {
		return err
	}
	if err := k.Starten(ctx); err != nil {
		return err
	}
	go statusAPI(ctx, k)

	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return err
	}
	_ = os.Remove(socket)
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	go func() { _ = (&http.Server{Handler: k.AdminAPI(), ReadHeaderTimeout: 10 * time.Second}).Serve(l) }()

	srv := &http.Server{Addr: ":" + strconv.Itoa(int(port)), Handler: k.Web(web.Handler()), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		TLSConfig: k.TLS(), ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0)}
	go func() {
		<-ctx.Done()
		sctx, ab := context.WithTimeout(context.Background(), 8*time.Second)
		defer ab()
		_ = srv.Shutdown(sctx)
	}()
	slog.Info("bereit", "version", version, "port", port)
	if c := k.Einmalcode(); c != "" {
		slog.Info("Erster Start. Öffne https://<Adresse dieses Geräts>:" + strconv.Itoa(int(port)) + " und gib diesen Einmalcode ein: " + c)
	}
	if err := srv.ListenAndServeTLS("", ""); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return k.DB.Close()
}

func gesund() error {
	port, err := config.Port("TB_WEB_PORT", 8443)
	if err != nil {
		return err
	}
	// Nur Lebenszeichen auf localhost, deshalb ohne Zertifikatsprüfung.
	cl := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec
	r, err := cl.Get("https://127.0.0.1:" + strconv.Itoa(int(port)) + "/healthz")
	if err != nil {
		return err
	}
	return r.Body.Close()
}

func pruefe() error {
	d, err := db.Oeffnen(ordner + "/node.db")
	if err != nil {
		return err
	}
	defer d.Close()
	c, err := d.Einstellungen()
	if err != nil {
		return err
	}
	if _, err := c.AusUmgebung(); err != nil {
		return err
	}
	z := &zertifikat.Verwalter{Ordner: ordner + "/tls", Domain: c.Domain, WebName: c.WebHost}
	schlecht := 0
	for _, b := range diagnose.Lauf(context.Background(), c, lager.Lager{Wurzel: speicher}, z) {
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

// api ruft die Admin-API über den lokalen Socket: node api GET /api/status
func api(arg []string) error {
	if len(arg) < 2 {
		return errors.New("Aufruf: node api <Methode> <Pfad> [JSON]")
	}
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}
	req, err := http.NewRequest(arg[0], "http://node"+arg[1], strings.NewReader(strings.Join(arg[2:], " "))) //nolint:gosec // geht nur an den lokalen Socket
	if err != nil {
		return err
	}
	r, err := c.Do(req) //nolint:gosec // geht nur an den lokalen Socket
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if _, err := io.Copy(os.Stdout, r.Body); err != nil {
		return err
	}
	if r.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", r.StatusCode)
	}
	return nil
}

func zuruecksetzen() error {
	d, err := db.Oeffnen(ordner + "/node.db")
	if err != nil {
		return err
	}
	defer d.Close()
	if err := (&knoten.Knoten{DB: d}).PasswortZuruecksetzen(); err != nil {
		return err
	}
	fmt.Println("Zurückgesetzt. Nach „docker compose restart node“ steht ein neuer Einmalcode im Log.")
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
	case "api":
		err = api(os.Args[2:])
	case "passwort-zuruecksetzen":
		err = zuruecksetzen()
	case "konfig-laden":
		// Datei über stdin, Passwort in TB_KONFIG_PASSWORT
		err = knoten.KonfigLaden(ordner, os.Stdin, os.Getenv("TB_KONFIG_PASSWORT"))
	case "version":
		fmt.Println(version)
	default:
		err = errors.New("Aufruf: node [diagnose|gesund|api|passwort-zuruecksetzen|konfig-laden|version]")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "FEHLER:", err)
		os.Exit(1)
	}
}
