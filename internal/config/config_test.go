package config

import (
	"strings"
	"testing"
)

const schluessel = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func basis() map[string]string {
	return map[string]string{
		"BB_WG_PORT": "41820", "BB_PEER_WG_PORT": "41821",
		"BB_TUNNEL_ADDR": "fd12:3456:789a::1", "BB_PEER_TUNNEL_ADDR": "fd12:3456:789a::2",
		"BB_PEER_PUBLIC_KEY": schluessel, "BB_PSK": schluessel,
		"BB_HOSTNAME": "node.example.com", "BB_DOMAIN": "example.com", "BB_PEER_HOSTNAME": "node.example.org",
		"BB_DYNDNS_URL": "https://ipv4.api.hosting.ionos.com/dns/v1/dyndns?q=GEHEIM",
	}
}

func TestEingaben(t *testing.T) {
	for _, f := range []struct {
		name, wert string
		netz, node bool // erwartet: gültig
	}{
		{"", "", true, true},
		{"BB_WG_PORT", "80", false, true},
		{"BB_WG_PORT", "abc", false, true},
		{"BB_WG_PORT", "", false, true},
		{"BB_WG_MTU", "1500", false, true},
		{"BB_TUNNEL_ADDR", "2001:db8::1", false, false},
		{"BB_TUNNEL_ADDR", "", false, false},
		{"BB_PEER_TUNNEL_ADDR", "fd12:3456:789a::1", false, false},
		{"BB_PEER_PUBLIC_KEY", "kurz", false, true},
		{"BB_PSK", "", false, true},
		{"BB_LAN_IF", "eth0; reboot", false, false},
		{"BB_ALTE_ADRESSE", "bald", false, true},
		{"BB_HOSTNAME", "node", true, false},
		{"BB_HOSTNAME", "a.b.example.com", true, false},
		{"BB_HOSTNAME", "-x.example.com", true, false},
		{"BB_PEER_HOSTNAME", "node.example.com", true, false},
		{"BB_PEER_HOSTNAME", "", true, true},
		{"BB_DYNDNS_URL", "http://ipv4.api.hosting.ionos.com/?q=GEHEIM", true, false},
		{"BB_DYNDNS_URL", "https://boeseionos.com/?q=GEHEIM", true, false},
		{"BB_DYNDNS_URL", "https://%zz?q=GEHEIM", true, false},
		{"BB_IONOS_PREFIX", "nur-prefix", true, false},
	} {
		t.Run(f.name+"="+f.wert, func(t *testing.T) {
			for k, v := range basis() {
				t.Setenv(k, v)
			}
			if f.name != "" {
				t.Setenv(f.name, f.wert)
			}
			_, e1 := LadeNetz()
			_, e2 := LadeNode()
			if (e1 == nil) != f.netz || (e2 == nil) != f.node {
				t.Fatalf("netz: %v, node: %v", e1, e2)
			}
			for _, e := range []error{e1, e2} {
				if e != nil && strings.Contains(e.Error(), "GEHEIM") {
					t.Fatal("Geheimnis in Fehlermeldung")
				}
			}
		})
	}
}
