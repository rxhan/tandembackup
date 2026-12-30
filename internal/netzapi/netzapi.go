// Package netzapi ist die schmale Schnittstelle zwischen node und netz.
package netzapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// Socket ist der gemeinsame Unix-Socket.
const Socket = "/run/bb/netz.sock"

// Status beschreibt Tunnel und Sperre.
type Status struct {
	PublicKey    string            `json:"public_key"`
	LanIf        string            `json:"lan_if"`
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
