// Package dnsprov kapselt DNS-Anbieter. Umgesetzt ist nur IONOS.
package dnsprov

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

// Anbieter aktualisiert Adressen und liefert die Zugangsdaten für DNS-01.
type Anbieter interface {
	SetzeAAAA(ctx context.Context, a netip.Addr) error
	// ACME nennt das acme.sh-Plugin und dessen Umgebungsvariablen.
	ACME() (plugin string, umgebung []string, ok bool)
}

// Ionos nutzt für laufende Updates nur die Update-URL, nie den API-Key.
type Ionos struct {
	UpdateURL, Prefix, Secret string
	Client                    *http.Client
}

// ErrNichtEingerichtet heißt: Es ist keine Update-URL hinterlegt.
var ErrNichtEingerichtet = errors.New("BB_DYNDNS_URL ist nicht eingetragen")

// SetzeAAAA meldet die Adresse an IONOS. Fehler enthalten nie die geheime URL.
func (i Ionos) SetzeAAAA(ctx context.Context, a netip.Addr) error {
	if i.UpdateURL == "" {
		return ErrNichtEingerichtet
	}
	u, err := url.Parse(i.UpdateURL)
	if err != nil {
		return errors.New("BB_DYNDNS_URL ist ungültig")
	}
	q := u.Query()
	q.Set("ipv6", a.String())
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return errors.New("BB_DYNDNS_URL ist ungültig")
	}
	c := i.Client
	if c == nil {
		c = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // url.Error enthält die vollständige URL
		}
		return fmt.Errorf("IONOS nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return errors.New("IONOS meldet zu viele Anfragen (HTTP 429)")
	case resp.StatusCode < 500:
		return fmt.Errorf("IONOS lehnt die Update-URL ab (HTTP %d). Bitte im Developer Portal neu erzeugen", resp.StatusCode)
	}
	return fmt.Errorf("IONOS hat eine Störung (HTTP %d)", resp.StatusCode)
}

// ACME liefert Plugin und Zugangsdaten für acme.sh.
func (i Ionos) ACME() (string, []string, bool) {
	if i.Prefix == "" || i.Secret == "" {
		return "", nil, false
	}
	return "dns_ionos", []string{"IONOS_PREFIX=" + i.Prefix, "IONOS_SECRET=" + i.Secret}, true
}
