// Package aufloesen fragt AAAA-Einträge direkt bei den zuständigen Nameservern ab.
package aufloesen

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// Aufloeser fragt autoritative Nameserver. Port ist nur für Tests änderbar.
type Aufloeser struct {
	Port      string
	Nameserv  func(ctx context.Context, name string) ([]string, error)
	Adressen  func(ctx context.Context, host string) ([]netip.Addr, error)
	Zeitlimit time.Duration
}

// Neu nutzt den Resolver des Systems nur, um die Nameserver zu finden.
func Neu() *Aufloeser {
	return &Aufloeser{
		Port: "53", Zeitlimit: 3 * time.Second,
		Nameserv: func(ctx context.Context, name string) ([]string, error) {
			l, err := net.DefaultResolver.LookupNS(ctx, name)
			var out []string
			for _, n := range l {
				out = append(out, n.Host)
			}
			return out, err
		},
		Adressen: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
	}
}

// AAAA liefert die Einträge aus der ersten autoritativen Antwort.
// Eine leere Liste ohne Fehler heißt: Der Name hat keinen AAAA-Eintrag.
func (a *Aufloeser) AAAA(ctx context.Context, name string) ([]netip.Addr, error) {
	ctx, abbrechen := context.WithTimeout(ctx, 20*time.Second)
	defer abbrechen()
	var server []string
	var letzter error
	for zone := strings.TrimSuffix(name, "."); strings.Contains(zone, "."); _, zone, _ = strings.Cut(zone, ".") {
		var err error
		if server, err = a.Nameserv(ctx, zone+"."); err == nil && len(server) > 0 {
			break
		}
		letzter = err
	}
	if len(server) == 0 {
		return nil, fmt.Errorf("keine Nameserver für %s gefunden: %w", name, letzter)
	}
	for _, s := range server {
		ips, err := a.Adressen(ctx, s)
		if err != nil {
			letzter = err
			continue
		}
		for _, ip := range ips {
			l, err := a.frage(ctx, net.JoinHostPort(ip.Unmap().String(), a.Port), name)
			if err == nil {
				return l, nil
			}
			letzter = err
		}
	}
	return nil, fmt.Errorf("kein zuständiger Nameserver für %s antwortet: %w", name, letzter)
}

func (a *Aufloeser) frage(ctx context.Context, server, name string) ([]netip.Addr, error) {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeAAAA)
	m.RecursionDesired = false
	var r *dns.Msg
	for _, netz := range []string{"udp", "tcp"} {
		var err error
		r, _, err = (&dns.Client{Net: netz, Timeout: a.Zeitlimit}).ExchangeContext(ctx, m, server)
		if err != nil {
			return nil, err
		}
		if !r.Truncated {
			break
		}
	}
	if !r.Authoritative {
		return nil, errors.New("Antwort ist nicht autoritativ")
	}
	if r.Rcode != dns.RcodeSuccess && r.Rcode != dns.RcodeNameError {
		return nil, fmt.Errorf("Nameserver meldet %s", dns.RcodeToString[r.Rcode])
	}
	var out []netip.Addr
	for _, rr := range r.Answer {
		if v, ok := rr.(*dns.AAAA); ok && strings.EqualFold(v.Hdr.Name, dns.Fqdn(name)) {
			if ip, ok := netip.AddrFromSlice(v.AAAA); ok {
				out = append(out, ip)
			}
		}
	}
	return out, nil
}
