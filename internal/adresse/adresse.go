// Package adresse prüft IPv6-Adressen und findet die eigene stabile Adresse.
package adresse

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

var global = netip.MustParsePrefix("2000::/3")

// Kernel-Flags aus /proc/net/if_inet6.
const (
	flagTemporaer = 0x01
	flagDadFehler = 0x08
	flagVeraltet  = 0x20
	flagVorlaeuf  = 0x40
)

// Global meldet, ob a eine global geroutete IPv6-Adresse ist.
func Global(a netip.Addr) bool {
	return a.Is6() && !a.Is4In6() && a.Zone() == "" && global.Contains(a)
}

// Gegenstelle wählt aus einer DNS-Antwort die eine plausible Adresse.
func Gegenstelle(antwort []netip.Addr) (netip.Addr, error) {
	switch {
	case len(antwort) == 0:
		return netip.Addr{}, errors.New("DNS-Antwort enthält keinen AAAA-Eintrag")
	case len(antwort) > 1:
		return netip.Addr{}, fmt.Errorf("DNS-Antwort enthält %d AAAA-Einträge, erwartet ist genau einer", len(antwort))
	case !Global(antwort[0]):
		return netip.Addr{}, fmt.Errorf("%s ist keine globale IPv6-Adresse", antwort[0])
	}
	return antwort[0], nil
}

// Eintrag ist eine Adresse einer Netzwerkschnittstelle.
type Eintrag struct {
	Praefix netip.Prefix
	Flags   uint64
}

// Temporaer meldet eine wechselnde Privacy-Adresse.
func (e Eintrag) Temporaer() bool { return e.Flags&flagTemporaer != 0 }

func (e Eintrag) nutzbar() bool {
	return e.Flags&(flagTemporaer|flagDadFehler|flagVeraltet|flagVorlaeuf) == 0
}

// Lesen liest die Adressen der Schnittstelle im Format von /proc/net/if_inet6.
func Lesen(r io.Reader, schnittstelle string) ([]Eintrag, error) {
	var out []Eintrag
	s := bufio.NewScanner(r)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) != 6 || f[5] != schnittstelle {
			continue
		}
		roh, err := hex.DecodeString(f[0])
		if err != nil || len(roh) != 16 {
			return nil, fmt.Errorf("unerwartete Adresse %q", f[0])
		}
		laenge, err := strconv.ParseUint(f[2], 16, 8)
		if err != nil {
			return nil, err
		}
		flags, err := strconv.ParseUint(f[4], 16, 32)
		if err != nil {
			return nil, err
		}
		out = append(out, Eintrag{netip.PrefixFrom(netip.AddrFrom16([16]byte(roh)), int(laenge)), flags})
	}
	return out, s.Err()
}

// Schnittstelle liest die aktuellen Adressen vom Kernel.
func Schnittstelle(name string) ([]Eintrag, error) {
	f, err := os.Open("/proc/net/if_inet6")
	if err != nil {
		return nil, fmt.Errorf("IPv6 ist auf diesem Gerät nicht aktiv: %w", err)
	}
	defer f.Close()
	return Lesen(f, name)
}

// Waehlen bestimmt die zu veröffentlichende Adresse. bevorzugt ist die Adresse,
// die der Kernel für ausgehende Pakete benutzt. warnung ist gesetzt, wenn beide
// nicht zusammenpassen.
func Waehlen(liste []Eintrag, bevorzugt netip.Addr) (a netip.Addr, warnung string, err error) {
	temporaer := false
	for _, e := range liste {
		if e.Praefix.Addr() == bevorzugt && e.Temporaer() {
			temporaer = true
		}
		if !Global(e.Praefix.Addr()) || !e.nutzbar() {
			continue
		}
		if !a.IsValid() || e.Praefix.Addr() == bevorzugt {
			a = e.Praefix.Addr()
		}
	}
	if !a.IsValid() {
		return a, "", errors.New("keine stabile globale IPv6-Adresse gefunden")
	}
	if temporaer {
		warnung = "Der Host nutzt für ausgehende Pakete eine wechselnde Privacy-Adresse. Die Gegenstelle verwirft diese Pakete. Bitte auf dem Host net.ipv6.conf.<Schnittstelle>.use_tempaddr=0 setzen (NetworkManager: ipv6.ip6-privacy=0)."
	}
	return a, warnung, nil
}

// Absender fragt den Kernel, mit welcher Adresse er ziel erreichen würde.
// Es wird kein Paket gesendet.
func Absender(ziel netip.Addr) netip.Addr {
	c, err := net.DialUDP("udp6", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ziel, 9)))
	if err != nil {
		return netip.Addr{}
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr()
}

// Eigene liefert die eigene stabile Adresse auf der Schnittstelle.
func Eigene(schnittstelle string, gegenstelle netip.Addr) (netip.Addr, string, error) {
	l, err := Schnittstelle(schnittstelle)
	if err != nil {
		return netip.Addr{}, "", err
	}
	if !gegenstelle.IsValid() {
		gegenstelle = netip.MustParseAddr("2000::1")
	}
	return Waehlen(l, Absender(gegenstelle))
}

// StandardSchnittstelle liest die Schnittstelle der Standardroute, erst IPv6, dann IPv4.
func StandardSchnittstelle() (string, error) {
	if b, err := os.ReadFile("/proc/net/ipv6_route"); err == nil {
		for _, z := range strings.Split(string(b), "\n") {
			f := strings.Fields(z)
			if len(f) == 10 && f[0] == strings.Repeat("0", 32) && f[1] == "00" && f[9] != "lo" {
				return f[9], nil
			}
		}
	}
	if b, err := os.ReadFile("/proc/net/route"); err == nil {
		for _, z := range strings.Split(string(b), "\n")[1:] {
			f := strings.Fields(z)
			if len(f) > 2 && f[1] == "00000000" {
				return f[0], nil
			}
		}
	}
	return "", errors.New("keine Standardroute gefunden, bitte TB_LAN_IF setzen")
}
