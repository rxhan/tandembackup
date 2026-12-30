package firewall

import (
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestAufbau(t *testing.T) {
	r := Regeln{WGIf: "bb0", LanIf: "eth0", WGPort: 41820, WebPort: 8443, StatusPort: 8081,
		Tunnel: netip.MustParseAddr("fd00::1"), PeerTunnel: netip.MustParseAddr("fd00::2")}
	if s := r.Aufbau(); strings.Contains(s, "elements") {
		t.Fatal("ohne bekannte Gegenstelle muss das Set leer sein:\n" + s)
	}
	r.Gegenstelle = netip.MustParseAddr("2001:db8::2")
	r.Heimnetz = []netip.Prefix{netip.MustParsePrefix("192.0.2.7/24"), netip.MustParsePrefix("2001:db8:a::7/64")}
	s := r.Aufbau()
	for _, soll := range []string{"elements = { 2001:db8::2 }", "192.0.2.0/24", "2001:db8:a::/64"} {
		if !strings.Contains(s, soll) {
			t.Errorf("fehlt: %s\n%s", soll, s)
		}
	}
}

func TestWechsel(t *testing.T) {
	a, b := netip.MustParseAddr("2001:db8::a"), netip.MustParseAddr("2001:db8::b")
	s := Wechsel(a, b, 5*time.Minute)
	if !strings.Contains(s, "2001:db8::a timeout 300s") || !strings.HasSuffix(s, "{ 2001:db8::b }\n") {
		t.Fatal(s)
	}
	if strings.Contains(Wechsel(b, b, time.Minute), "timeout") {
		t.Fatal("unveränderte Adresse darf nicht ablaufen")
	}
}
