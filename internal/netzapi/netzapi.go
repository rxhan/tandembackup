// Package netzapi ist die schmale Schnittstelle zwischen node und netz.
package netzapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"

	"tandembackup/internal/config"
)

// Socket ist der gemeinsame Unix-Socket.
const Socket = "/run/tb/netz.sock"

// Status beschreibt Tunnel und Sperre.
type Status struct {
	PublicKey    string            `json:"public_key"`
	LanIf        string            `json:"lan_if"`
	Eingerichtet bool              `json:"eingerichtet"`
	MitGegenst   bool              `json:"mit_gegenstelle"`
	Gegenstelle  netip.Addr        `json:"gegenstelle"`
	Handshake    time.Time         `json:"handshake"`
	Empfangen    uint64            `json:"empfangen"`
	Gesendet     uint64            `json:"gesendet"`
	Verworfen    map[string]uint64 `json:"verworfen"`
	MTU          int               `json:"mtu"`
	FirewallOk   bool              `json:"firewall_ok"`
	HeimnetzAnz  int               `json:"heimnetze"`
	FirewallText string            `json:"firewall_text,omitempty"`
}

// Peer ist der Auftrag „Adresse der Gegenstelle setzen“.
type Peer struct {
	Adresse netip.Addr `json:"adresse"`
}

// StatusPort ist der feste Port für Status-API und Gast-Repository im Tunnel.
const StatusPort = 8081

// Konfig sind die Tunnel-Einstellungen, die netz dauerhaft speichert.
type Konfig struct {
	WGPort     int        `json:"wg_port"`
	PeerPort   int        `json:"peer_port"`
	MTU        int        `json:"mtu"`
	Tunnel     netip.Addr `json:"tunnel"`
	PeerTunnel netip.Addr `json:"peer_tunnel"`
	PeerKey    string     `json:"peer_key"`
	PSK        string     `json:"psk"`
	Uebergang  int        `json:"uebergang"` // Sekunden
}

// MitGegenstelle meldet, ob die Kopplung vollständig ist.
func (k Konfig) MitGegenstelle() bool { return k.PeerKey != "" }

// Pruefen lehnt alles ab, was den Zweck des Tunnels verlässt. netz vertraut
// node nicht blind.
func (k Konfig) Pruefen() error {
	ula := netip.MustParsePrefix("fc00::/7")
	for _, a := range []netip.Addr{k.Tunnel, k.PeerTunnel} {
		if !a.Is6() || a.Zone() != "" || !ula.Contains(a) {
			return errors.New("Tunneladressen müssen private IPv6-Adressen sein")
		}
	}
	ports := []int{k.WGPort}
	if k.MitGegenstelle() {
		ports = append(ports, k.PeerPort)
		if config.Schluessel(k.PeerKey) != nil || config.Schluessel(k.PSK) != nil {
			return errors.New("ungültiger Schlüssel")
		}
	}
	for _, p := range ports {
		if p < 1024 || p > 65535 {
			return errors.New("ungültiger Port")
		}
	}
	if k.Tunnel == k.PeerTunnel || k.MTU < 1280 || k.MTU > 1420 || k.Uebergang < 1 || k.Uebergang > 3600 {
		return errors.New("ungültige Tunnel-Einstellungen")
	}
	return nil
}

// Konfigurieren übergibt die Einstellungen. Unveränderte haben keine Wirkung.
func Konfigurieren(ctx context.Context, k Konfig) error {
	return ruf(ctx, http.MethodPost, "/konfig", k, nil)
}

// NeuerPSK erzeugt einen Pre-Shared Key mit dem wg-Werkzeug.
func NeuerPSK(ctx context.Context) (s string, err error) {
	err = ruf(ctx, http.MethodPost, "/psk", nil, &s)
	return s, err
}

var client = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", Socket)
	}},
}

func ruf(ctx context.Context, methode, pfad string, rein, raus any) error {
	var body bytes.Buffer
	if rein != nil {
		if err := json.NewEncoder(&body).Encode(rein); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, methode, "http://netz"+pfad, &body)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Netzwerk-Container nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Netzwerk-Container meldet HTTP %d", resp.StatusCode)
	}
	if raus == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(raus)
}

// Lesen liefert den aktuellen Status.
func Lesen(ctx context.Context) (s Status, err error) {
	err = ruf(ctx, http.MethodGet, "/status", nil, &s)
	return s, err
}

// Setzen meldet die im DNS gefundene Adresse der Gegenstelle.
func Setzen(ctx context.Context, a netip.Addr) error {
	return ruf(ctx, http.MethodPost, "/peer", Peer{a}, nil)
}
