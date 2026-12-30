// Package config beschreibt und prüft die Einstellungen eines Nodes.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// Einstellungen liegen in der Datenbank. Eine gesetzte Umgebungsvariable (Tag
// env) hat Vorrang. Felder mit geheim:"1" zeigt die Oberfläche nur maskiert.
type Einstellungen struct {
	Name       string `json:"name" env:"TB_NAME"`
	Domain     string `json:"domain" env:"TB_DOMAIN"`
	Hostname   string `json:"hostname" env:"TB_HOSTNAME"`
	WebHost    string `json:"web_hostname" env:"TB_WEB_HOSTNAME"` // leer = Hostname
	WGPort     int    `json:"wg_port" env:"TB_WG_PORT"`
	WGMTU      int    `json:"wg_mtu" env:"TB_WG_MTU"`
	Tunnel     string `json:"tunnel" env:"TB_TUNNEL_ADDR"`
	PeerTunnel string `json:"peer_tunnel" env:"TB_PEER_TUNNEL_ADDR"`
	PeerName   string `json:"peer_name"`
	PeerHost   string `json:"peer_hostname" env:"TB_PEER_HOSTNAME"`
	PeerPort   int    `json:"peer_port" env:"TB_PEER_WG_PORT"`
	PeerKey    string `json:"peer_key" env:"TB_PEER_PUBLIC_KEY"`
	PSK        string `json:"psk" env:"TB_PSK" geheim:"1"`

	IonosPrefix   string `json:"ionos_prefix" env:"TB_IONOS_PREFIX" geheim:"1"`
	IonosSecret   string `json:"ionos_secret" env:"TB_IONOS_SECRET" geheim:"1"`
	ACMEServer    string `json:"acme_server" env:"TB_ACME_SERVER"`
	ACMEWarten    int    `json:"acme_warten" env:"TB_ACME_DNS_WARTEN"`
	DNSAbstand    int    `json:"dns_abstand" env:"TB_DNS_ABSTAND"`
	AlteAdresse   int    `json:"alte_adresse" env:"TB_ALTE_ADRESSE"`
	GastToken     string `json:"gast_token" geheim:"1"`      // damit melden wir uns beim Partner an
	GastTokenHash string `json:"gast_token_hash" geheim:"1"` // damit prüfen wir den Partner

	GastLimitGB     int    `json:"gast_limit_gb" env:"TB_GAST_LIMIT_GB"`
	RueckfallTage   int    `json:"rueckfall_tage" env:"TB_RUECKFALL_TAGE"`
	WartungStunde   int    `json:"wartung_stunde" env:"TB_WARTUNG_STUNDE"`
	WartungTage     int    `json:"wartung_tage" env:"TB_WARTUNG_TAGE"`
	Aufbewahrung    string `json:"aufbewahrung" env:"TB_AUFBEWAHRUNG"`
	WarnStunden     int    `json:"warn_stunden" env:"TB_WARN_STUNDEN"`
	BandbreiteTag   int    `json:"bandbreite_tag"`   // KiB/s, 0 = unbegrenzt
	BandbreiteNacht int    `json:"bandbreite_nacht"` // KiB/s, 0 = unbegrenzt
	TagVon          int    `json:"tag_von"`
	TagBis          int    `json:"tag_bis"`

	SMTPServer      string `json:"smtp_server" env:"TB_SMTP_SERVER"`
	SMTPNutzer      string `json:"smtp_nutzer" env:"TB_SMTP_NUTZER"`
	SMTPPasswort    string `json:"smtp_passwort" env:"TB_SMTP_PASSWORT" geheim:"1"`
	MailVon         string `json:"mail_von" env:"TB_MAIL_VON"`
	MailAn          string `json:"mail_an" env:"TB_MAIL_AN"`
	GotifyURL       string `json:"gotify_url" env:"TB_GOTIFY_URL"`
	GotifyToken     string `json:"gotify_token" env:"TB_GOTIFY_TOKEN" geheim:"1"`
	UpdateHinweis   bool   `json:"update_hinweis" env:"TB_UPDATE_HINWEIS"`
	AssistentFertig bool   `json:"assistent_fertig"`
}

// Standard liefert sinnvolle Vorgaben.
func Standard() Einstellungen {
	return Einstellungen{WGMTU: 1400, ACMEServer: "letsencrypt_test", ACMEWarten: 120, DNSAbstand: 60, AlteAdresse: 300,
		GastLimitGB: 500, RueckfallTage: 14, WartungStunde: 4, WartungTage: 7, Aufbewahrung: "1y", WarnStunden: 72,
		TagVon: 7, TagBis: 23, UpdateHinweis: true}
}

// AusUmgebung überschreibt Werte mit gesetzten Umgebungsvariablen und nennt
// die betroffenen Felder, damit die Oberfläche sie als „fest vorgegeben“ zeigt.
func (e *Einstellungen) AusUmgebung() (fest []string, err error) {
	v := reflect.ValueOf(e).Elem()
	for i := range v.NumField() {
		f := v.Type().Field(i)
		s := strings.TrimSpace(os.Getenv(f.Tag.Get("env")))
		if f.Tag.Get("env") == "" || s == "" {
			continue
		}
		fest = append(fest, f.Tag.Get("json"))
		switch f.Type.Kind() {
		case reflect.String:
			v.Field(i).SetString(s)
		case reflect.Int:
			n, e := strconv.Atoi(s)
			if e != nil {
				err = errors.Join(err, fmt.Errorf("%s: muss eine Zahl sein", f.Tag.Get("env")))
				continue
			}
			v.Field(i).SetInt(int64(n))
		case reflect.Bool:
			v.Field(i).SetBool(s == "1" || s == "true" || s == "ja")
		}
	}
	return fest, err
}

// Maske ersetzt Geheimnisse für die Anzeige.
const Maske = "••••••••"

// Maskiert liefert eine Kopie ohne Geheimnisse.
func (e Einstellungen) Maskiert() Einstellungen {
	v := reflect.ValueOf(&e).Elem()
	for i := range v.NumField() {
		if v.Type().Field(i).Tag.Get("geheim") != "" && v.Field(i).String() != "" {
			v.Field(i).SetString(Maske)
		}
	}
	return e
}

// Uebernehmen ersetzt in neu jede Maske durch den bisherigen Wert.
func (e Einstellungen) Uebernehmen(neu *Einstellungen) {
	a, n := reflect.ValueOf(e), reflect.ValueOf(neu).Elem()
	for i := range n.NumField() {
		if n.Type().Field(i).Tag.Get("geheim") != "" && n.Field(i).String() == Maske {
			n.Field(i).Set(a.Field(i))
		}
	}
}

var (
	labelRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	dauerRE = regexp.MustCompile(`^([1-9][0-9]{0,3}y)?([1-9][0-9]{0,3}m)?([1-9][0-9]{0,3}d)?([1-9][0-9]{0,3}h)?$`)
	nameRE  = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,39}$`)
)

// Schluessel prüft einen WireGuard-Schlüssel (32 Byte, Base64).
func Schluessel(s string) error {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(b) != 32 {
		return errors.New("Das ist kein gültiger WireGuard-Schlüssel. Er hat 44 Zeichen und endet auf =.")
	}
	return nil
}

// Hostname prüft einen vollständigen DNS-Namen.
func Hostname(s string) error {
	teile := strings.Split(s, ".")
	ok := len(s) <= 253 && len(teile) >= 2
	for _, t := range teile {
		ok = ok && labelRE.MatchString(t)
	}
	if !ok {
		return errors.New("Bitte den vollständigen Namen eingeben, z. B. node.example.com.")
	}
	return nil
}

// Anzeigename prüft Namen von Nodes, Geräten und Plänen.
func Anzeigename(s string) error {
	if !nameRE.MatchString(s) {
		return errors.New("Bitte 1 bis 40 Zeichen: Buchstaben, Ziffern, Leerzeichen, Punkt, Binde- oder Unterstrich.")
	}
	return nil
}

func ula(s string) bool {
	a, err := netip.ParseAddr(s)
	return err == nil && a.Is6() && a.Zone() == "" && netip.MustParsePrefix("fc00::/7").Contains(a)
}

// Pruefen prüft das Format. Leere Felder sind erlaubt, solange der Assistent
// noch nicht so weit ist. Der Schlüssel der Ergebnisse ist der JSON-Name.
// Geheime Werte kommen in keiner Meldung vor.
func (e Einstellungen) Pruefen() map[string]string {
	f := map[string]string{}
	v := reflect.ValueOf(e)
	for i := range v.NumField() {
		if t := v.Type().Field(i).Tag; t.Get("geheim") != "" && strings.Contains(v.Field(i).String(), "•") {
			f[t.Get("json")] = "Der Wert enthält noch Punkte der verdeckten Anzeige. Bitte das Feld leeren und den neuen Wert vollständig eingeben."
		}
	}
	bereich := func(name string, w, min, max int) {
		if w < min || w > max {
			f[name] = fmt.Sprintf("Bitte eine Zahl von %d bis %d eingeben.", min, max)
		}
	}
	host := func(name, w string) {
		if w != "" {
			if err := Hostname(w); err != nil {
				f[name] = err.Error()
			}
		}
	}
	if e.Name != "" {
		if err := Anzeigename(e.Name); err != nil {
			f["name"] = err.Error()
		}
	}
	host("domain", e.Domain)
	host("hostname", e.Hostname)
	host("web_hostname", e.WebHost)
	host("peer_hostname", e.PeerHost)
	if f["domain"] == "" && f["hostname"] == "" && e.Hostname != "" {
		if _, rest, _ := strings.Cut(e.Hostname, "."); rest != e.Domain {
			f["hostname"] = "Der Name muss genau eine Ebene unter deiner Domain liegen, z. B. node.example.com bei example.com. Sonst passt das Zertifikat nicht."
		}
	}
	if e.PeerHost != "" && e.PeerHost == e.Hostname {
		f["peer_hostname"] = "Das ist dein eigener Name. Hier gehört der Name deines Tandempartners hin."
	}
	if e.WGPort != 0 {
		bereich("wg_port", e.WGPort, 1024, 65535)
	}
	if e.PeerPort != 0 {
		bereich("peer_port", e.PeerPort, 1024, 65535)
	}
	bereich("wg_mtu", e.WGMTU, 1280, 1420)
	bereich("acme_warten", e.ACMEWarten, 1, 900)
	bereich("dns_abstand", e.DNSAbstand, 5, 3600)
	bereich("alte_adresse", e.AlteAdresse, 1, 3600)
	bereich("gast_limit_gb", e.GastLimitGB, 0, 1_000_000)
	bereich("rueckfall_tage", e.RueckfallTage, 1, 365)
	bereich("wartung_stunde", e.WartungStunde, 0, 23)
	bereich("wartung_tage", e.WartungTage, 1, 90)
	bereich("warn_stunden", e.WarnStunden, 1, 8760)
	bereich("bandbreite_tag", e.BandbreiteTag, 0, 10_000_000)
	bereich("bandbreite_nacht", e.BandbreiteNacht, 0, 10_000_000)
	bereich("tag_von", e.TagVon, 0, 23)
	bereich("tag_bis", e.TagBis, 0, 23)
	for name, w := range map[string]string{"tunnel": e.Tunnel, "peer_tunnel": e.PeerTunnel} {
		if w != "" && !ula(w) {
			f[name] = "Bitte eine private IPv6-Adresse (ULA) eingeben, z. B. fd12:3456:789a::1."
		}
	}
	if e.Tunnel != "" && e.Tunnel == e.PeerTunnel {
		f["peer_tunnel"] = "Beide Tunneladressen sind gleich. Sie müssen sich unterscheiden."
	}
	for name, w := range map[string]string{"peer_key": e.PeerKey, "psk": e.PSK} {
		if w != "" {
			if err := Schluessel(w); err != nil {
				f[name] = err.Error()
			}
		}
	}
	if e.Aufbewahrung == "" || !dauerRE.MatchString(e.Aufbewahrung) {
		f["aufbewahrung"] = "Bitte eine Dauer eingeben, z. B. 1y für ein Jahr, 6m für sechs Monate oder 90d für 90 Tage."
	}
	if (e.IonosPrefix == "") != (e.IonosSecret == "") {
		f["ionos_secret"] = "Der API-Key besteht aus zwei Teilen, Prefix und Secret. Bitte beide eintragen."
	}
	if e.GotifyURL != "" {
		if u, err := url.Parse(e.GotifyURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			f["gotify_url"] = "Bitte die Adresse deines Gotify-Servers eingeben, z. B. https://gotify.example.com."
		}
	}
	if e.GotifyURL != "" && e.GotifyToken == "" {
		f["gotify_token"] = "Bitte auch den App-Token eintragen. Du findest ihn in Gotify unter „Apps“."
	} else if e.GotifyURL == "" && e.GotifyToken != "" {
		f["gotify_url"] = "Bitte auch die Adresse deines Gotify-Servers eintragen."
	}
	if e.SMTPServer != "" {
		if h, p, ok := strings.Cut(e.SMTPServer, ":"); !ok || h == "" || p == "" {
			f["smtp_server"] = "Bitte Server und Port eingeben, z. B. smtp.example.com:587."
		}
		if !strings.Contains(e.MailVon, "@") {
			f["mail_von"] = "Bitte eine E-Mail-Adresse eingeben."
		}
		if !strings.Contains(e.MailAn, "@") {
			f["mail_an"] = "Bitte eine E-Mail-Adresse eingeben."
		}
	}
	return f
}

// WebName ist der Name, unter dem Browser und Geräte den Node öffnen.
func (e Einstellungen) WebName() string {
	if e.WebHost != "" {
		return e.WebHost
	}
	return e.Hostname
}

// Gekoppelt meldet, ob alle Angaben für den Tunnel da sind.
func (e Einstellungen) Gekoppelt() bool {
	return e.WGPort != 0 && e.PeerPort != 0 && e.Tunnel != "" && e.PeerTunnel != "" && e.PeerKey != "" && e.PSK != "" && e.PeerHost != ""
}

// Port liest einen Port aus der Umgebung.
func Port(name string, standard int) (uint16, error) {
	s := os.Getenv(name)
	if s == "" {
		return uint16(standard), nil //nolint:gosec // feste Werte
	}
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil || n < 1024 {
		return 0, fmt.Errorf("%s: muss eine Zahl von 1024 bis 65535 sein", name)
	}
	return uint16(n), nil
}

var schnittstelleRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)

// LanIf liest den Namen der Schnittstelle zum Heimnetz.
func LanIf() (string, error) {
	s := os.Getenv("TB_LAN_IF")
	if s != "" && !schnittstelleRE.MatchString(s) {
		return "", errors.New("TB_LAN_IF: kein gültiger Schnittstellenname, z. B. eth0")
	}
	return s, nil
}
