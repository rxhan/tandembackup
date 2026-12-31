// Package knoten ist die Steuerung eines Nodes.
package knoten

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"tandembackup/internal/adresse"
	"tandembackup/internal/aufloesen"
	"tandembackup/internal/config"
	"tandembackup/internal/db"
	"tandembackup/internal/dnsprov"
	"tandembackup/internal/lager"
	"tandembackup/internal/netzapi"
	"tandembackup/internal/zertifikat"
)

// Knoten hält den Zustand eines laufenden Nodes.
type Knoten struct {
	DB      *db.DB
	L       lager.Lager
	Ordner  string // Konfiguration
	Version string
	LanIf   string
	WebPort uint16
	Zert    *zertifikat.Verwalter
	DNS     *aufloesen.Aufloeser

	mu     sync.RWMutex
	e      config.Einstellungen
	fest   []string
	tore   map[string]*tor
	netz   netzapi.Status
	peerOK time.Time
	peer   PeerStatus

	anhaengen, schreiben *restServer
	partner              *http.Client
	weck                 chan struct{}
	pruefJetzt           chan chan error
	zaehler              Zaehler
	fortschritt          sync.Map // Repo-ID → Fortschritt
	einmalcode           string
	versuche             versuche
	zertWeck             chan struct{}
	fensterBis           atomic.Int64 // Unix-Zeit; immer nur ein Fenster je Node
	mess                 messung
}

// Zaehler misst Verkehr seit dem Start.
type Zaehler struct{ GeraeteRein, GeraeteRaus, TunnelRein, TunnelRaus atomic.Int64 }

// Fortschritt beschreibt eine laufende Weiterleitung.
type Fortschritt struct {
	Repo    string `json:"repo"`
	Gesamt  int64  `json:"gesamt"`
	Fertig  int64  `json:"fertig"`
	Beginn  int64  `json:"beginn"`
	Restsek int64  `json:"rest_sekunden"`
}

// PeerStatus ist die Antwort der Status-API des Partners.
type PeerStatus struct {
	API        int             `json:"api"`
	Version    string          `json:"version"`
	Frei       int64           `json:"frei"`
	Limit      int64           `json:"limit"`
	Belegt     int64           `json:"belegt"`
	Bestaetigt map[string]bool `json:"bestaetigt"` // Repos mit bestätigtem Löschschlüssel
}

// Neu lädt Einstellungen und Datenbank.
func Neu(ordner, speicher, version, lanIf string, webPort uint16) (*Knoten, error) {
	d, err := db.Oeffnen(filepath.Join(ordner, "node.db"))
	if err != nil {
		return nil, err
	}
	k := &Knoten{DB: d, L: lager.Lager{Wurzel: speicher}, Ordner: ordner, Version: version, LanIf: lanIf, WebPort: webPort,
		DNS: aufloesen.Neu(), tore: map[string]*tor{}, weck: make(chan struct{}, 1), pruefJetzt: make(chan chan error), zertWeck: make(chan struct{}, 1),
		partner: &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 4, ResponseHeaderTimeout: 2 * time.Minute, IdleConnTimeout: 30 * time.Second}}}
	if err := k.laden(); err != nil {
		return nil, err
	}
	k.Zert = &zertifikat.Verwalter{Ordner: filepath.Join(ordner, "tls")}
	return k, nil
}

func (k *Knoten) laden() error {
	e, err := k.DB.Einstellungen()
	if err != nil {
		return err
	}
	fest, err := e.AusUmgebung()
	if err != nil {
		return err
	}
	if f := e.Pruefen(); len(f) > 0 {
		for name, t := range f {
			err = errors.Join(err, fmt.Errorf("%s: %s", name, t))
		}
		return fmt.Errorf("Einstellungen fehlerhaft:\n%w", err)
	}
	k.mu.Lock()
	k.e, k.fest = e, fest
	k.mu.Unlock()
	return nil
}

// E liefert die aktuellen Einstellungen.
func (k *Knoten) E() config.Einstellungen {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.e
}

// Aendern speichert geänderte Einstellungen und wendet sie an.
func (k *Knoten) Aendern(ctx context.Context, f func(*config.Einstellungen)) (map[string]string, error) {
	e, err := k.DB.Einstellungen()
	if err != nil {
		return nil, err
	}
	f(&e)
	if m := e.Pruefen(); len(m) > 0 {
		return m, nil
	}
	wirksam := e // so, wie es nach dem Laden mit den Umgebungsvariablen gilt
	if _, err := wirksam.AusUmgebung(); err != nil {
		return nil, err
	}
	if m := wirksam.Pruefen(); len(m) > 0 {
		return m, nil
	}
	if err := k.DB.Speichern(e); err != nil {
		return nil, err
	}
	if err := k.laden(); err != nil {
		return nil, err
	}
	weck(k.zertWeck)
	return nil, k.netzAnwenden(ctx)
}

func weck(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (k *Knoten) netzAnwenden(ctx context.Context) error {
	e := k.E()
	if e.WGPort == 0 || e.Tunnel == "" || e.PeerTunnel == "" {
		return nil
	}
	n := netzapi.Konfig{WGPort: e.WGPort, MTU: e.WGMTU, Uebergang: e.AlteAdresse,
		Tunnel: netip.MustParseAddr(e.Tunnel), PeerTunnel: netip.MustParseAddr(e.PeerTunnel)}
	if e.Gekoppelt() {
		n.PeerKey, n.PSK, n.PeerPort = e.PeerKey, e.PSK, e.PeerPort
	}
	return netzapi.Konfigurieren(ctx, n)
}

// Anbieter liefert den DNS-Anbieter mit aktuellen Zugangsdaten.
func (k *Knoten) Anbieter() dnsprov.Anbieter {
	e := k.E()
	return dnsprov.Ionos{Prefix: e.IonosPrefix, Secret: e.IonosSecret}
}

func schlafe(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// zufall erzeugt ein Geheimnis mit 160 Bit.
func zufall() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b) // schlägt laut Go-Dokumentation nie fehl
	return hex.EncodeToString(b)
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// ereignis protokolliert und benachrichtigt bei neuen Warnungen und Fehlern.
func (k *Knoten) ereignis(stufe, art, text string) (neu bool) {
	if !k.DB.Ereignis(stufe, art, text) {
		return false
	}
	slog.Info("Ereignis", "stufe", stufe, "art", art, "text", text)
	if stufe != "info" {
		go k.benachrichtigen(stufe, text)
	}
	return true
}

// vermerk hält einen Vorgang immer fest, ohne zu benachrichtigen.
func (k *Knoten) vermerk(stufe, art, text string) {
	slog.Info("Ereignis", "stufe", stufe, "art", art, "text", text)
	_ = k.DB.Vermerke(stufe, art, text)
}

// Starten startet alle Hintergrundaufgaben. netz muss bereit sein.
func (k *Knoten) Starten(ctx context.Context) error {
	if err := k.netzAnwenden(ctx); err != nil {
		slog.Error("Tunnel-Einstellungen", "fehler", err)
	}
	k.anhaengen = neuerServer(k.L.Wurzel, "anhaengen", true)
	k.schreiben = neuerServer(k.L.Wurzel, "wartung", false)
	go k.anhaengen.dauerhaft(ctx)
	for _, f := range []func(context.Context){k.schleifeGegenstelle, k.schleifeDynDNS, k.schleifeZertifikat, k.schleifeWeiterleiten,
		k.schleifePruefen, k.schleifePlan, k.schleifeMessen, k.schleifeNetz} {
		go f(ctx)
	}
	return nil
}

type meldung struct{ zuletzt string }

func (m *meldung) zeige(text string) {
	if text != m.zuletzt && text != "" {
		slog.Warn(text)
	}
	m.zuletzt = text
}

func (k *Knoten) schleifeGegenstelle(ctx context.Context) {
	var m meldung
	for ok := true; ok; ok = schlafe(ctx, k.abstand()) {
		e := k.E()
		if !e.Gekoppelt() {
			continue
		}
		l, err := k.DNS.AAAA(ctx, e.PeerHost)
		var a netip.Addr
		if err == nil {
			if a, err = adresse.Gegenstelle(l); err != nil {
				k.ereignis("warnung", "dns", "Der DNS-Eintrag des Partners ist unbrauchbar: "+err.Error()+". Die bisherige Adresse gilt weiter.")
			}
		}
		if err == nil {
			err = netzapi.Setzen(ctx, a)
		}
		if err != nil {
			m.zeige("Adresse der Gegenstelle nicht übernommen, die bisherige gilt weiter: " + err.Error())
		} else {
			m.zeige("")
		}
	}
}

func (k *Knoten) abstand() time.Duration { return time.Duration(k.E().DNSAbstand) * time.Second }

func (k *Knoten) schleifeDynDNS(ctx context.Context) {
	var m, hinweis meldung
	var w dnsprov.Waechter
	fehler := 0
	for ok := true; ok; ok = schlafe(ctx, k.abstand()) {
		e := k.E()
		if e.Hostname == "" || e.IonosSecret == "" {
			continue
		}
		eigene, warnung, err := adresse.Eigene(k.LanIf, k.Netz().Gegenstelle)
		hinweis.zeige(warnung)
		if err != nil {
			m.zeige("DynDNS: " + err.Error())
			continue
		}
		l, dnsErr := k.DNS.AAAA(ctx, e.Hostname)
		if !w.Melden(eigene, l, dnsErr, time.Now()) {
			continue
		}
		if err := k.Anbieter().SetzeAAAA(ctx, e.Hostname, eigene); err != nil {
			m.zeige("DynDNS: " + err.Error())
			// Kurz nach einem Adresswechsel ist IONOS oft noch nicht erreichbar.
			if fehler++; fehler > 1 {
				k.ereignis("warnung", "dns", "Der eigene DNS-Eintrag konnte nicht gesetzt werden: "+err.Error()+".")
			}
			continue
		}
		m.zeige("")
		fehler = 0
		w.Gemeldet(eigene, time.Now())
		slog.Info("DNS-Eintrag aktualisiert", "adresse", eigene)
	}
}

func (k *Knoten) schleifeZertifikat(ctx context.Context) {
	for {
		e := k.E()
		pause := 12 * time.Hour
		if e.WebName() != "" && e.IonosSecret != "" {
			k.Zert.Einstellen(e.WebName(), e.ACMEServer, e.ACMEWarten, k.Anbieter())
			neu, err := k.Zert.Erneuern(ctx)
			if err != nil {
				k.ereignis("fehler", "zertifikat", err.Error())
				pause = time.Hour // schont die Limits von Let's Encrypt
			} else if neu {
				k.ereignis("info", "zertifikat", "Zertifikat ausgestellt")
			}
		}
		ende := time.After(pause)
	warten:
		for {
			select {
			case <-ctx.Done():
				return
			case <-ende:
				break warten
			case <-k.zertWeck:
				// Unveränderte Zugangsdaten lösen keinen neuen Versuch aus.
				if k.E().WebName() != e.WebName() { // Eingabe abwarten, Fehlversuche zählen bei Let's Encrypt
					schlafe(ctx, 10*time.Second)
					break warten
				}
				if n := k.E(); n.ACMEServer != e.ACMEServer || n.IonosSecret != e.IonosSecret || n.IonosPrefix != e.IonosPrefix {
					break warten
				}
			}
		}
	}
}

// Netz liefert den letzten bekannten Tunnelstatus.
func (k *Knoten) Netz() netzapi.Status {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.netz
}

func (k *Knoten) schleifeNetz(ctx context.Context) {
	for ok := true; ok; ok = schlafe(ctx, 5*time.Second) {
		n, err := netzapi.Lesen(ctx)
		if err != nil {
			continue
		}
		// netz wurde neu aufgesetzt und kennt die Einstellungen nicht mehr.
		if !n.Eingerichtet && k.E().WGPort != 0 {
			_ = k.netzAnwenden(ctx)
		}
		var p PeerStatus
		perr := errors.New("nicht gekoppelt")
		if n.MitGegenst {
			p, perr = k.fragePeer(ctx)
		}
		k.mu.Lock()
		k.netz = n
		if perr == nil {
			k.peer, k.peerOK = p, time.Now()
		}
		k.mu.Unlock()
	}
}

func (k *Knoten) fragePeer(ctx context.Context) (p PeerStatus, err error) {
	ctx, ab := context.WithTimeout(ctx, 4*time.Second)
	defer ab()
	r, err := k.rufPartner(ctx, http.MethodGet, "/v1/status", nil, 0)
	if err != nil {
		return p, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return p, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	return p, json.NewDecoder(r.Body).Decode(&p)
}

// Peer liefert den letzten Status des Partners und dessen Alter.
func (k *Knoten) Peer() (PeerStatus, time.Time) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.peer, k.peerOK
}
