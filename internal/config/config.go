// Package config liest und prüft die Einstellungen aus Umgebungsvariablen.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Netz sind die Einstellungen des Netzwerk-Containers.
type Netz struct {
	LanIf       string
	WGPort      uint16
	PeerPort    uint16
	WebPort     uint16
	StatusPort  uint16
	MTU         int
	Tunnel      netip.Addr
	PeerTunnel  netip.Addr
	PeerKey     string
	PSK         string
	Uebergang   time.Duration
	MitGegenst  bool
	HeimnetzAkt time.Duration
}

// Node sind die Einstellungen des Haupt-Containers.
type Node struct {
	LanIf       string
	Hostname    string
	Domain      string
	PeerHost    string
	WebPort     uint16
	StatusPort  uint16
	Tunnel      netip.Addr
	PeerTunnel  netip.Addr
	DNSAbstand  time.Duration
	DynDNSURL   string
	IonosPrefix string
	IonosSecret string
	ACMEServer  string
	DNSWarten   int
}

type leser struct{ fehler []error }

func (l *leser) schlecht(name, text string) {
	l.fehler = append(l.fehler, fmt.Errorf("%s: %s", name, text))
}

func text(name, standard string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return standard
}

func (l *leser) zahl(name string, standard, min, max int) int {
	v := text(name, "")
	if v == "" {
		return standard
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || n > max {
		l.schlecht(name, fmt.Sprintf("muss eine Zahl von %d bis %d sein", min, max))
		return standard
	}
	return n
}

func (l *leser) port(name string, standard int) uint16 {
	return uint16(l.zahl(name, standard, 1024, 65535)) //nolint:gosec // Bereich geprüft
}

func (l *leser) dauer(name string, standard, min time.Duration) time.Duration {
	v := text(name, "")
	if v == "" {
		return standard
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < min {
		l.schlecht(name, fmt.Sprintf("muss eine Dauer ab %s sein, z. B. 60s oder 5m", min))
		return standard
	}
	return d
}

func (l *leser) ula(name string) netip.Addr {
	a, err := netip.ParseAddr(text(name, ""))
	if err != nil || !a.Is6() || a.Zone() != "" || !netip.MustParsePrefix("fc00::/7").Contains(a) {
		l.schlecht(name, "muss eine private IPv6-Adresse (ULA) sein, z. B. fd12:3456:789a::1")
	}
	return a
}

var schnittstelleRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)

func (l *leser) schnittstelle() string {
	v := text("BB_LAN_IF", "")
	if v != "" && !schnittstelleRE.MatchString(v) {
		l.schlecht("BB_LAN_IF", "ist kein gültiger Schnittstellenname, z. B. eth0")
	}
	return v
}

// Schluessel prüft einen WireGuard-Schlüssel (32 Byte, Base64).
func Schluessel(s string) error {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(b) != 32 {
		return errors.New("ist kein gültiger WireGuard-Schlüssel (44 Zeichen, endet auf =)")
	}
	return nil
}

var labelRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Hostname prüft einen vollständigen DNS-Namen.
func Hostname(s string) error {
	teile := strings.Split(s, ".")
	if len(s) > 253 || len(teile) < 2 {
		return errors.New("ist kein vollständiger Name, z. B. node.example.com")
	}
	for _, t := range teile {
		if !labelRE.MatchString(t) {
			return errors.New("ist kein gültiger Name, z. B. node.example.com")
		}
	}
	return nil
}

func (l *leser) tunnel() (a, b netip.Addr) {
	a, b = l.ula("BB_TUNNEL_ADDR"), l.ula("BB_PEER_TUNNEL_ADDR")
	if a.IsValid() && a == b {
		l.schlecht("BB_PEER_TUNNEL_ADDR", "muss sich von BB_TUNNEL_ADDR unterscheiden")
	}
	return a, b
}

// LadeNetz liest die Einstellungen des Netzwerk-Containers.
func LadeNetz() (Netz, error) {
	l := &leser{}
	n := Netz{
		LanIf:       l.schnittstelle(),
		WGPort:      l.port("BB_WG_PORT", 0),
		PeerPort:    l.port("BB_PEER_WG_PORT", 0),
		WebPort:     l.port("BB_WEB_PORT", 8443),
		StatusPort:  l.port("BB_STATUS_PORT", 8081),
		MTU:         l.zahl("BB_WG_MTU", 1400, 1280, 1420),
		PeerKey:     text("BB_PEER_PUBLIC_KEY", ""),
		PSK:         text("BB_PSK", ""),
		Uebergang:   l.dauer("BB_ALTE_ADRESSE", 5*time.Minute, time.Second),
		HeimnetzAkt: 10 * time.Second,
	}
	n.Tunnel, n.PeerTunnel = l.tunnel()
	if n.WGPort == 0 {
		l.schlecht("BB_WG_PORT", "fehlt. Bitte einen zufälligen Port zwischen 20000 und 60000 eintragen")
	}
	if n.PeerKey != "" || n.PSK != "" {
		n.MitGegenst = true
		if err := Schluessel(n.PeerKey); err != nil {
			l.schlecht("BB_PEER_PUBLIC_KEY", err.Error())
		}
		if err := Schluessel(n.PSK); err != nil {
			l.schlecht("BB_PSK", err.Error())
		}
		if n.PeerPort == 0 {
			l.schlecht("BB_PEER_WG_PORT", "fehlt. Diesen Port nennt dir dein Bruder")
		}
	}
	return n, errors.Join(l.fehler...)
}

// LadeNode liest die Einstellungen des Haupt-Containers.
func LadeNode() (Node, error) {
	l := &leser{}
	n := Node{
		LanIf:       l.schnittstelle(),
		Hostname:    strings.ToLower(text("BB_HOSTNAME", "")),
		Domain:      strings.ToLower(text("BB_DOMAIN", "")),
		PeerHost:    strings.ToLower(text("BB_PEER_HOSTNAME", "")),
		WebPort:     l.port("BB_WEB_PORT", 8443),
		StatusPort:  l.port("BB_STATUS_PORT", 8081),
		DNSAbstand:  l.dauer("BB_DNS_ABSTAND", time.Minute, 5*time.Second),
		DynDNSURL:   text("BB_DYNDNS_URL", ""),
		IonosPrefix: text("BB_IONOS_PREFIX", ""),
		IonosSecret: text("BB_IONOS_SECRET", ""),
		ACMEServer:  text("BB_ACME_SERVER", "letsencrypt_test"),
		DNSWarten:   l.zahl("BB_ACME_DNS_WARTEN", 120, 1, 900),
	}
	n.Tunnel, n.PeerTunnel = l.tunnel()
	if err := Hostname(n.Hostname); err != nil {
		l.schlecht("BB_HOSTNAME", err.Error())
	}
	if err := Hostname(n.Domain); err != nil {
		l.schlecht("BB_DOMAIN", err.Error())
	} else if _, rest, _ := strings.Cut(n.Hostname, "."); rest != n.Domain {
		l.schlecht("BB_HOSTNAME", "muss genau eine Ebene unter BB_DOMAIN liegen, damit das Wildcard-Zertifikat passt")
	}
	if n.PeerHost != "" {
		if err := Hostname(n.PeerHost); err != nil {
			l.schlecht("BB_PEER_HOSTNAME", err.Error())
		} else if n.PeerHost == n.Hostname {
			l.schlecht("BB_PEER_HOSTNAME", "ist der eigene Name. Hier gehört der Name deines Bruders hin")
		}
	}
	if n.DynDNSURL != "" {
		// Den Wert nie in die Meldung aufnehmen, er ist geheim.
		if u, err := url.Parse(n.DynDNSURL); err != nil || u.Scheme != "https" || u.Host == "" {
			l.schlecht("BB_DYNDNS_URL", "muss die vollständige Update-URL von IONOS sein und mit https:// beginnen")
		} else if h := u.Hostname(); h != "ionos.com" && !strings.HasSuffix(h, ".ionos.com") {
			l.schlecht("BB_DYNDNS_URL", "zeigt nicht auf ionos.com")
		}
	}
	if (n.IonosPrefix == "") != (n.IonosSecret == "") {
		l.schlecht("BB_IONOS_PREFIX/BB_IONOS_SECRET", "bitte beide Teile des API-Keys eintragen oder keinen")
	}
	return n, errors.Join(l.fehler...)
}
