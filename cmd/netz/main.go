// netz verwaltet nur zwei Dinge auf dem Host: die WireGuard-Schnittstelle bb0
// und die nftables-Tabelle "inet bruderbackup".
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"bruderbackup/internal/adresse"
	"bruderbackup/internal/config"
	"bruderbackup/internal/firewall"
	"bruderbackup/internal/netzapi"
)

const (
	wgIf   = "bb0"
	ordner = "/state"
)

func lauf(stdin, name string, arg ...string) (string, error) {
	ctx, abbrechen := context.WithTimeout(context.Background(), 10*time.Second)
	defer abbrechen()
	c := exec.CommandContext(ctx, name, arg...) //nolint:gosec // nur feste Programme, geprüfte Argumente
	c.Stdin = strings.NewReader(stdin)
	b, err := c.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}

func nft(regeln string) error { _, err := lauf(regeln, "nft", "-f", "-"); return err }

// schreibe ersetzt eine Datei so, dass ein Stromausfall sie nicht halb zurücklässt.
func schreibe(name, inhalt string) error {
	ziel := filepath.Join(ordner, name)
	f, err := os.OpenFile(ziel+".neu", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(inhalt)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(ziel+".neu", ziel)
}

func schluessel() (oeffentlich string, err error) {
	b, err := os.ReadFile(filepath.Join(ordner, "private.key"))
	if errors.Is(err, os.ErrNotExist) {
		neu, err := lauf("", "wg", "genkey")
		if err != nil {
			return "", err
		}
		if err := schreibe("private.key", neu+"\n"); err != nil {
			return "", err
		}
		b = []byte(neu)
	} else if err != nil {
		return "", err
	}
	return lauf(string(b), "wg", "pubkey")
}

type dienst struct {
	lanIf    string
	webPort  uint16
	cfg      netzapi.Konfig
	pub      string
	mu       sync.Mutex
	aktuell  netip.Addr
	heimnetz []netip.Prefix
	fwFehler error
}

func (d *dienst) netze() ([]netip.Prefix, error) {
	out := []netip.Prefix{netip.MustParsePrefix("fe80::/10")}
	l, err := adresse.Schnittstelle(d.lanIf)
	if err != nil {
		return nil, err
	}
	ula := netip.MustParsePrefix("fc00::/7")
	for _, e := range l {
		if a := e.Praefix.Addr(); (adresse.Global(a) || ula.Contains(a)) && e.Praefix.Bits() >= 48 {
			out = append(out, e.Praefix.Masked())
		}
	}
	i, err := net.InterfaceByName(d.lanIf)
	if err != nil {
		return nil, err
	}
	v4, err := i.Addrs()
	if err != nil {
		return nil, err
	}
	for _, a := range v4 {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() {
			out = append(out, p.Masked())
		}
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int { return strings.Compare(a.String(), b.String()) })
	return slices.Compact(out), nil
}

func (d *dienst) firewall() error {
	return nft(firewall.Regeln{WGIf: wgIf, LanIf: d.lanIf, WGPort: uint16(d.cfg.WGPort), WebPort: d.webPort, //nolint:gosec // geprüft
		StatusPort: netzapi.StatusPort, Tunnel: d.cfg.Tunnel, PeerTunnel: d.cfg.PeerTunnel,
		Gegenstelle: d.aktuell, Heimnetz: d.heimnetz}.Aufbau())
}

func (d *dienst) wireguard() error {
	_, _ = lauf("", "ip", "link", "del", wgIf) // Rest eines früheren Laufs, nur unser Name
	if d.cfg.WGPort == 0 {
		return nil
	}
	befehle := [][]string{
		{"ip", "link", "add", wgIf, "type", "wireguard"},
		{"ip", "link", "set", wgIf, "mtu", strconv.Itoa(d.cfg.MTU)},
		{"wg", "set", wgIf, "listen-port", strconv.Itoa(d.cfg.WGPort), "private-key", filepath.Join(ordner, "private.key")},
		{"ip", "-6", "addr", "add", d.cfg.Tunnel.String() + "/128", "dev", wgIf},
	}
	if d.cfg.MitGegenstelle() {
		if err := schreibe("psk", d.cfg.PSK+"\n"); err != nil {
			return err
		}
		p := []string{"wg", "set", wgIf, "peer", d.cfg.PeerKey, "preshared-key", filepath.Join(ordner, "psk"),
			"allowed-ips", d.cfg.PeerTunnel.String() + "/128", "persistent-keepalive", "25"}
		if d.aktuell.IsValid() {
			p = append(p, "endpoint", d.endpunkt())
		}
		befehle = append(befehle, p)
	}
	befehle = append(befehle, []string{"ip", "link", "set", wgIf, "up"},
		[]string{"ip", "-6", "route", "replace", d.cfg.PeerTunnel.String() + "/128", "dev", wgIf})
	for _, b := range befehle {
		if _, err := lauf("", b[0], b[1:]...); err != nil {
			return err
		}
	}
	return nil
}

func (d *dienst) endpunkt() string {
	return netip.AddrPortFrom(d.aktuell, uint16(d.cfg.PeerPort)).String() //nolint:gosec // geprüft
}

// peer übernimmt eine neue Adresse. Reihenfolge: erst Sperre, dann Endpunkt, dann merken.
func (d *dienst) peer(a netip.Addr) error {
	if !d.cfg.MitGegenstelle() {
		return errors.New("keine Gegenstelle eingerichtet")
	}
	if !adresse.Global(a) {
		return errors.New("keine globale IPv6-Adresse")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	neu := a != d.aktuell
	if neu {
		if err := nft(firewall.Wechsel(d.aktuell, a, time.Duration(d.cfg.Uebergang)*time.Second)); err != nil {
			return err
		}
		slog.Info("Adresse der Gegenstelle gewechselt", "alt", d.aktuell, "neu", a)
		d.aktuell = a
	}
	if h, _, _, _ := d.wgWerte(); neu || time.Since(h) > 135*time.Second {
		if _, err := lauf("", "wg", "set", wgIf, "peer", d.cfg.PeerKey, "endpoint", d.endpunkt()); err != nil {
			return err
		}
	}
	if neu {
		return schreibe("gegenstelle", a.String()+"\n")
	}
	return nil
}

func (d *dienst) wgWerte() (h time.Time, rx, tx uint64, err error) {
	s, err := lauf("", "wg", "show", wgIf, "dump")
	if err != nil {
		return h, 0, 0, err
	}
	z := strings.Split(s, "\n")
	if len(z) < 2 {
		return h, 0, 0, nil
	}
	f := strings.Split(z[1], "\t")
	if len(f) < 8 {
		return h, 0, 0, errors.New("unerwartete Ausgabe von wg")
	}
	if n, _ := strconv.ParseInt(f[4], 10, 64); n > 0 {
		h = time.Unix(n, 0)
	}
	rx, _ = strconv.ParseUint(f[5], 10, 64)
	tx, _ = strconv.ParseUint(f[6], 10, 64)
	return h, rx, tx, nil
}

func (d *dienst) status() (netzapi.Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := netzapi.Status{PublicKey: d.pub, LanIf: d.lanIf, Eingerichtet: d.cfg.WGPort != 0, MitGegenst: d.cfg.MitGegenstelle(), Gegenstelle: d.aktuell,
		MTU: d.cfg.MTU, HeimnetzAnz: len(d.heimnetz), Verworfen: map[string]uint64{}, FirewallOk: d.fwFehler == nil}
	if d.fwFehler != nil {
		s.FirewallText = d.fwFehler.Error()
	}
	if d.cfg.WGPort == 0 {
		return s, nil
	}
	var err error
	if s.Handshake, s.Empfangen, s.Gesendet, err = d.wgWerte(); err != nil {
		return s, err
	}
	aus, err := lauf("", "nft", "-j", "list", "counters", "table", "inet", "bruderbackup")
	if err != nil {
		return s, err
	}
	var j struct {
		Nftables []struct {
			Counter *struct {
				Name    string `json:"name"`
				Packets uint64 `json:"packets"`
			} `json:"counter"`
		} `json:"nftables"`
	}
	if err := json.Unmarshal([]byte(aus), &j); err != nil {
		return s, err
	}
	for _, e := range j.Nftables {
		if e.Counter != nil {
			s.Verworfen[e.Counter.Name] = e.Counter.Packets
		}
	}
	return s, nil
}

// konfig übernimmt neue Tunnel-Einstellungen und speichert sie.
func (d *dienst) konfig(k netzapi.Konfig) error {
	if err := k.Pruefen(); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if k == d.cfg {
		return nil
	}
	if k.PeerKey != d.cfg.PeerKey { // andere Gegenstelle: alte Adresse darf nicht mehr gelten
		d.aktuell = netip.Addr{}
		if err := schreibe("gegenstelle", ""); err != nil {
			return err
		}
	}
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	d.cfg = k
	if err := errors.Join(d.firewall(), d.wireguard()); err != nil {
		return err
	}
	slog.Info("Tunnel-Einstellungen übernommen")
	return schreibe("konfig.json", string(b))
}

// pflege passt die Heimnetze an und stellt die Tabelle wieder her, falls sie
// jemand gelöscht hat (z. B. "nft flush ruleset" durch eine andere Firewall).
func (d *dienst) pflege() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fwFehler = func() error {
		if _, err := lauf("", "nft", "list", "chain", "inet", "bruderbackup", "wireguard"); err != nil {
			slog.Warn("eigene Firewall-Tabelle fehlt, wird neu angelegt")
			return d.firewall()
		}
		n, err := d.netze()
		if err != nil {
			return err
		}
		if slices.Equal(n, d.heimnetz) {
			return nil
		}
		if err := nft(firewall.Heimnetz(n)); err != nil {
			return err
		}
		d.heimnetz = n
		slog.Info("Heimnetz aktualisiert", "netze", n)
		return nil
	}()
	if d.fwFehler != nil {
		slog.Error("Firewall", "fehler", d.fwFehler)
	}
}

func start() error {
	lanIf, err := config.LanIf()
	if err != nil {
		return err
	}
	if lanIf == "" {
		if lanIf, err = adresse.StandardSchnittstelle(); err != nil {
			return err
		}
	}
	webPort, err := config.Port("BB_WEB_PORT", 8443)
	if err != nil {
		return err
	}
	d := &dienst{lanIf: lanIf, webPort: webPort}
	if b, err := os.ReadFile(filepath.Join(ordner, "konfig.json")); err == nil {
		var k netzapi.Konfig
		if json.Unmarshal(b, &k) == nil && k.Pruefen() == nil {
			d.cfg = k
		}
	}
	if d.pub, err = schluessel(); err != nil {
		return err
	}
	if b, err := os.ReadFile(filepath.Join(ordner, "gegenstelle")); err == nil {
		if a, err := netip.ParseAddr(strings.TrimSpace(string(b))); err == nil && adresse.Global(a) {
			d.aktuell = a
		}
	}
	if d.heimnetz, err = d.netze(); err != nil {
		return err
	}
	// Erst sperren, dann den Port öffnen.
	if err := d.firewall(); err != nil {
		return err
	}
	if err := d.wireguard(); err != nil {
		return err
	}
	slog.Info("bereit", "öffentlicher_schlüssel", d.pub, "schnittstelle", lanIf, "gegenstelle", d.aktuell)

	_ = os.Remove(netzapi.Socket)
	syscall.Umask(0o117)
	l, err := net.Listen("unix", netzapi.Socket)
	if err != nil {
		return err
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		s, err := d.status()
		if err != nil {
			slog.Error("Status", "fehler", err)
			http.Error(w, "Fehler", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(s)
	})
	m.HandleFunc("POST /peer", func(w http.ResponseWriter, r *http.Request) {
		var p netzapi.Peer
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p) != nil {
			http.Error(w, "ungültig", http.StatusBadRequest)
			return
		}
		if err := d.peer(p.Adresse); err != nil {
			slog.Error("Gegenstelle setzen", "fehler", err)
			http.Error(w, "abgelehnt", http.StatusUnprocessableEntity)
		}
	})
	m.HandleFunc("POST /konfig", func(w http.ResponseWriter, r *http.Request) {
		var k netzapi.Konfig
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&k) != nil {
			http.Error(w, "ungültig", http.StatusBadRequest)
			return
		}
		if err := d.konfig(k); err != nil {
			slog.Error("Einstellungen", "fehler", err)
			http.Error(w, "abgelehnt", http.StatusUnprocessableEntity)
		}
	})
	m.HandleFunc("POST /psk", func(w http.ResponseWriter, _ *http.Request) {
		p, err := lauf("", "wg", "genpsk")
		if err != nil {
			http.Error(w, "Fehler", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(p)
	})
	srv := &http.Server{Handler: m, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()

	ctx, halt := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer halt()
	t := time.NewTicker(10 * time.Second)
	for {
		select {
		case <-t.C:
			d.pflege()
		case <-ctx.Done():
			_ = srv.Close()
			// Die Tabelle bleibt absichtlich: Ohne sie wäre die Weboberfläche kurz offen.
			_, _ = lauf("", "ip", "link", "del", wgIf)
			return nil
		}
	}
}

func main() {
	var err error
	switch strings.Join(os.Args[1:], " ") {
	case "":
		err = start()
	case "gesund":
		ctx, abbrechen := context.WithTimeout(context.Background(), 5*time.Second)
		defer abbrechen()
		var s netzapi.Status
		if s, err = netzapi.Lesen(ctx); err == nil && !s.FirewallOk {
			err = errors.New(s.FirewallText)
		}
	case "schluessel":
		var p string
		if p, err = schluessel(); err == nil {
			fmt.Println(p)
		}
	case "psk":
		var p string
		if p, err = lauf("", "wg", "genpsk"); err == nil {
			fmt.Println(p)
		}
	case "aufraeumen":
		_, _ = lauf("", "ip", "link", "del", wgIf)
		_, err = lauf("", "nft", "delete", "table", "inet", "bruderbackup")
	default:
		err = errors.New("Aufruf: netz [gesund|schluessel|psk|aufraeumen]")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "FEHLER:", err)
		os.Exit(1)
	}
}
