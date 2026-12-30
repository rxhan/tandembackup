// Package firewall erzeugt die Regeln der eigenen nftables-Tabelle.
// Andere Tabellen des Hosts werden nie gelesen oder verändert.
package firewall

import (
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// Tabelle ist der Name der eigenen Tabelle.
const Tabelle = "inet tandembackup"

// Regeln sind die festen Werte des Regelwerks.
type Regeln struct {
	WGIf, LanIf                 string
	WGPort, WebPort, StatusPort uint16
	Tunnel, PeerTunnel          netip.Addr
	Gegenstelle                 netip.Addr // ungültig = Set bleibt leer = alles gesperrt
	Heimnetz                    []netip.Prefix
}

// Aufbau ersetzt die eigene Tabelle in einer einzigen Transaktion.
func (r Regeln) Aufbau() string {
	start := ""
	if !r.Tunnel.IsValid() { // noch nicht eingerichtet: Platzhalter, die nichts erlauben
		r.Tunnel, r.PeerTunnel = netip.MustParseAddr("100::1"), netip.MustParseAddr("100::2")
	}
	if r.Gegenstelle.IsValid() {
		start = "elements = { " + r.Gegenstelle.String() + " }"
	}
	wg := "# WireGuard noch nicht eingerichtet"
	if r.WGPort != 0 {
		wg = fmt.Sprintf("udp dport %d jump wireguard", r.WGPort)
	}
	s := fmt.Sprintf(`table %[1]s {}
delete table %[1]s
table %[1]s {
	set gegenstelle { type ipv6_addr; flags timeout; %[2]s
	}
	set heim6 { type ipv6_addr; flags interval; auto-merge; }
	set heim4 { type ipv4_addr; flags interval; auto-merge; }
	counter fremd_wg {}
	counter fremd_web {}
	counter fremd_tunnel {}
	counter fremd_weiter {}

	chain eingang {
		type filter hook input priority filter - 10; policy accept;
		iifname "%[3]s" jump aus_tunnel
		iifname != { "%[3]s", "lo" } ip6 daddr %[4]s counter name fremd_tunnel drop
		%[10]s
		tcp dport { %[6]d, %[7]d } jump web
	}
	chain wireguard {
		ip6 saddr @gegenstelle return
		counter name fremd_wg drop
	}
	chain web {
		iifname "lo" return
		iifname "%[8]s" tcp dport %[6]d ip6 saddr @heim6 return
		iifname "%[8]s" tcp dport %[6]d ip saddr @heim4 return
		counter name fremd_web drop
	}
	chain aus_tunnel { # "tunnel" ist ab nftables 1.1.7 reserviert
		ip6 saddr != %[9]s counter name fremd_tunnel drop
		ip6 daddr != %[4]s counter name fremd_tunnel drop
		ct state established,related accept
		icmpv6 type echo-request accept
		tcp dport %[7]d accept
		counter name fremd_tunnel drop
	}
	chain weiter {
		type filter hook forward priority filter - 10; policy accept;
		iifname "%[3]s" counter name fremd_weiter drop
		oifname "%[3]s" counter name fremd_weiter drop
	}
}
`, Tabelle, start, r.WGIf, r.Tunnel, 0, r.WebPort, r.StatusPort, r.LanIf, r.PeerTunnel, wg)
	return s + Heimnetz(r.Heimnetz)
}

// Heimnetz ersetzt die erlaubten Netze für Weboberfläche und Geräte.
func Heimnetz(netze []netip.Prefix) string {
	var v4, v6 []string
	for _, p := range netze {
		p = p.Masked()
		if p.Addr().Is4() {
			v4 = append(v4, p.String())
		} else {
			v6 = append(v6, p.String())
		}
	}
	s := fmt.Sprintf("flush set %[1]s heim4\nflush set %[1]s heim6\n", Tabelle)
	if len(v4) > 0 {
		s += fmt.Sprintf("add element %s heim4 { %s }\n", Tabelle, strings.Join(v4, ", "))
	}
	if len(v6) > 0 {
		s += fmt.Sprintf("add element %s heim6 { %s }\n", Tabelle, strings.Join(v6, ", "))
	}
	return s
}

// Wechsel erlaubt die neue Adresse dauerhaft und die alte nur noch für uebergang.
// Das Ablaufen übernimmt der Kernel, auch wenn dieses Programm nicht mehr läuft.
func Wechsel(alt, neu netip.Addr, uebergang time.Duration) string {
	setze := func(a netip.Addr, zusatz string) string {
		return fmt.Sprintf("add element %[1]s gegenstelle { %[2]s }\ndelete element %[1]s gegenstelle { %[2]s }\nadd element %[1]s gegenstelle { %[2]s%[3]s }\n", Tabelle, a, zusatz)
	}
	s := ""
	if alt.IsValid() && alt != neu {
		s += setze(alt, fmt.Sprintf(" timeout %ds", int(uebergang.Seconds())))
	}
	return s + setze(neu, "")
}
