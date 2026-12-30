// Package dnsprov kapselt DNS-Anbieter. Umgesetzt ist nur IONOS.
package dnsprov

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Anbieter aktualisiert Adressen und liefert die Zugangsdaten für DNS-01.
type Anbieter interface {
	SetzeAAAA(ctx context.Context, name string, a netip.Addr) error
	// ACME nennt das acme.sh-Plugin und dessen Umgebungsvariablen.
	ACME() (plugin string, umgebung []string, ok bool)
}

const (
	ionosAPI = "https://api.hosting.ionos.com/dns/v1/zones"
	ttl      = 60 // Sekunden, das Minimum bei IONOS
)

// Ionos spricht die DNS-API von IONOS mit dem API-Key an.
type Ionos struct {
	Prefix, Secret string
	Client         *http.Client
}

// ErrNichtEingerichtet heißt: Es ist kein API-Key hinterlegt.
var ErrNichtEingerichtet = errors.New("Es ist noch kein API-Key von IONOS eingetragen")

// Prüfung in der Oberfläche und Hintergrundaufgabe dürfen nicht gleichzeitig
// denselben Eintrag anlegen.
var schreiben sync.Mutex

type zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type eintrag struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name,omitempty"`
	Type     string `json:"type,omitempty"`
	Content  string `json:"content"`
	TTL      int    `json:"ttl"`
	Prio     int    `json:"prio"`
	Disabled bool   `json:"disabled"`
}

// ruf sendet eine Anfrage. Fehler enthalten nie den API-Key.
func (i Ionos) ruf(ctx context.Context, methode, pfad string, ein, aus any) error {
	var koerper io.Reader
	if ein != nil {
		b, err := json.Marshal(ein)
		if err != nil {
			return err
		}
		koerper = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, methode, ionosAPI+pfad, koerper)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", i.Prefix+"."+i.Secret)
	req.Header.Set("Accept", "application/json")
	if ein != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := i.Client
	if c == nil {
		c = &http.Client{Timeout: 20 * time.Second}
	}
	r, err := c.Do(req)
	if err != nil {
		return errors.New("IONOS ist nicht erreichbar. Bitte Internetverbindung prüfen und erneut versuchen")
	}
	defer r.Body.Close()
	switch s := r.StatusCode; {
	case s == http.StatusUnauthorized || s == http.StatusForbidden:
		return errors.New("IONOS lehnt den API-Key ab. Bitte Prefix und Secret neu kopieren oder im Developer Portal einen neuen Key erzeugen")
	case s == http.StatusTooManyRequests:
		return errors.New("IONOS meldet zu viele Anfragen (HTTP 429)")
	case s >= 500:
		return fmt.Errorf("IONOS hat eine Störung (HTTP %d). Bitte später erneut versuchen", s)
	case s < 200 || s >= 300:
		return fmt.Errorf("IONOS lehnt die Änderung des DNS-Eintrags ab (HTTP %d). Bitte im IONOS-Konto prüfen, ob es für diese Adresse schon einen anderen Eintrag gibt", s)
	}
	if aus == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<16))
		return nil
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(aus) != nil {
		return errors.New("Unerwartete Antwort von IONOS")
	}
	return nil
}

// SetzeAAAA sorgt dafür, dass name genau einen AAAA-Eintrag mit der Adresse a
// hat. Andere Namen und andere Eintragstypen bleiben unberührt.
func (i Ionos) SetzeAAAA(ctx context.Context, name string, a netip.Addr) error {
	if i.Prefix == "" || i.Secret == "" {
		return ErrNichtEingerichtet
	}
	schreiben.Lock()
	defer schreiben.Unlock()
	var zonen []zone
	if err := i.ruf(ctx, http.MethodGet, "", nil, &zonen); err != nil {
		return err
	}
	var z zone
	for _, x := range zonen {
		if (name == x.Name || strings.HasSuffix(name, "."+x.Name)) && len(x.Name) > len(z.Name) {
			z = x
		}
	}
	if z.ID == "" {
		return errors.New("Die Domain gehört nicht zu diesem IONOS-Konto")
	}
	pfad := "/" + url.PathEscape(z.ID)
	var d struct {
		Records []eintrag `json:"records"`
	}
	if err := i.ruf(ctx, http.MethodGet, pfad+"?"+url.Values{"recordName": {name}, "recordType": {"AAAA"}}.Encode(), nil, &d); err != nil {
		return err
	}
	var da []eintrag // nicht auf den Filter der Gegenseite verlassen
	for _, e := range d.Records {
		if e.ID != "" && e.Type == "AAAA" && strings.EqualFold(e.Name, name) {
			da = append(da, e)
		}
	}
	pfad += "/records"
	if len(da) == 0 {
		return i.ruf(ctx, http.MethodPost, pfad, []eintrag{{Name: name, Type: "AAAA", Content: a.String(), TTL: ttl}}, nil)
	}
	if alt, err := netip.ParseAddr(da[0].Content); err != nil || alt != a || da[0].Disabled {
		if err := i.ruf(ctx, http.MethodPut, pfad+"/"+url.PathEscape(da[0].ID), eintrag{Content: a.String(), TTL: ttl}, nil); err != nil {
			return err
		}
	}
	for _, e := range da[1:] { // der Partner nimmt nur einen eindeutigen Eintrag an
		if err := i.ruf(ctx, http.MethodDelete, pfad+"/"+url.PathEscape(e.ID), nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// ACME liefert Plugin und Zugangsdaten für acme.sh.
func (i Ionos) ACME() (string, []string, bool) {
	if i.Prefix == "" || i.Secret == "" {
		return "", nil, false
	}
	return "dns_ionos", []string{"IONOS_PREFIX=" + i.Prefix, "IONOS_SECRET=" + i.Secret}, true
}

// Zonen listet die Domains, auf die der API-Key Zugriff hat.
func (i Ionos) Zonen(ctx context.Context) ([]string, error) {
	var z []zone
	if err := i.ruf(ctx, http.MethodGet, "", nil, &z); err != nil {
		return nil, err
	}
	l := make([]string, 0, len(z))
	for _, x := range z {
		l = append(l, x.Name)
	}
	return l, nil
}
