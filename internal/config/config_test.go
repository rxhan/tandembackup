package config

import (
	"encoding/json"
	"strings"
	"testing"
)

const schluessel = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func basis() Einstellungen {
	e := Standard()
	e.Name, e.Domain, e.Hostname = "haus-a", "example.com", "node.example.com"
	e.WGPort, e.PeerPort, e.Tunnel, e.PeerTunnel = 41820, 41821, "fd12:3456:789a::1", "fd12:3456:789a::2"
	e.PeerHost, e.PeerKey, e.PSK = "node.example.org", schluessel, schluessel
	e.IonosPrefix, e.IonosSecret = "p", "GEHEIM"
	return e
}

// Für jedes Feld ein gültiger und mindestens ein ungültiger Wert.
func TestEingaben(t *testing.T) {
	if f := basis().Pruefen(); len(f) != 0 {
		t.Fatal(f)
	}
	if f := Standard().Pruefen(); len(f) != 0 {
		t.Fatal("leerer Assistent muss gültig sein:", f)
	}
	for _, c := range []struct {
		feld, wert string
		ok         bool
	}{
		{"name", `"Haus Süd"`, true}, {"name", `"<script>"`, false},
		{"domain", `"example"`, false}, {"hostname", `"node"`, false}, {"hostname", `"a.b.example.com"`, true}, {"hostname", `"node.example.net"`, false}, {"hostname", `"-x.example.com"`, false},
		{"peer_hostname", `"node.example.com"`, false}, {"peer_hostname", `""`, true}, {"peer_hostname", `"x y.example.org"`, false},
		{"wg_port", `80`, false}, {"wg_port", `70000`, false}, {"wg_port", `50000`, true}, {"peer_port", `1`, false},
		{"wg_mtu", `1500`, false}, {"wg_mtu", `1280`, true},
		{"tunnel", `"2001:db8::1"`, false}, {"tunnel", `"abc"`, false}, {"peer_tunnel", `"fd12:3456:789a::1"`, false},
		{"peer_key", `"kurz"`, false}, {"psk", `"kurz"`, false},
		{"ionos_secret", `"••••••••GEHEIM"`, false},
		{"ionos_prefix", `""`, false}, {"aufbewahrung", `"1y"`, true}, {"aufbewahrung", `"6m15d"`, true}, {"aufbewahrung", `""`, false}, {"aufbewahrung", `"immer"`, false},
		{"gast_limit_gb", `-1`, false}, {"rueckfall_tage", `0`, false}, {"wartung_stunde", `24`, false}, {"wartung_tage", `0`, false}, {"warn_stunden", `0`, false},
		{"dns_abstand", `1`, false}, {"alte_adresse", `0`, false}, {"acme_warten", `0`, false}, {"bandbreite_tag", `-1`, false}, {"bandbreite_nacht", `-1`, false}, {"tag_von", `24`, false}, {"tag_bis", `24`, false},
		{"gotify_url", `"gotify"`, false}, {"gotify_url", `"http://gotify.example.com"`, false}, {"gotify_url", `"https://gotify.example.com/?token=x"`, false}, {"gotify_token", `"nur-token"`, false}, {"web_hostname", `"kein name"`, false}, {"web_hostname", `"web.innen.example.net"`, true}, {"smtp_server", `"mail"`, false},
	} {
		t.Run(c.feld+"="+c.wert, func(t *testing.T) {
			e := basis()
			if err := json.Unmarshal([]byte(`{"`+c.feld+`":`+c.wert+`}`), &e); err != nil {
				t.Fatal(err)
			}
			f := e.Pruefen()
			if (len(f) == 0) != c.ok {
				t.Fatal(f)
			}
			for _, m := range f {
				if strings.Contains(m, "GEHEIM") {
					t.Fatal("Geheimnis in Meldung")
				}
			}
		})
	}
}

func TestMaskeUndUmgebung(t *testing.T) {
	e := basis()
	m := e.Maskiert()
	if m.PSK != Maske || m.IonosSecret != Maske || m.PeerKey != schluessel || e.PSK != schluessel {
		t.Fatal(m)
	}
	m.Name = "neu"
	e.Uebernehmen(&m)
	if m.PSK != schluessel || m.Name != "neu" {
		t.Fatal(m)
	}
	t.Setenv("TB_WG_PORT", "50001")
	fest, err := e.AusUmgebung()
	if err != nil || e.WGPort != 50001 || len(fest) != 1 || fest[0] != "wg_port" {
		t.Fatal(fest, err)
	}
	t.Setenv("TB_WG_PORT", "x")
	if _, err := e.AusUmgebung(); err == nil {
		t.Fatal("ungültige Zahl")
	}
}
