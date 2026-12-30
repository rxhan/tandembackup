package aufloesen

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestAAAA(t *testing.T) {
	var auth atomic.Bool // der Testserver liest in eigenen Goroutinen
	var code atomic.Int64
	auth.Store(true)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		m := new(dns.Msg)
		m.SetRcode(q, int(code.Load()))
		m.Authoritative = auth.Load()
		if code.Load() == dns.RcodeSuccess {
			rr, _ := dns.NewRR(q.Question[0].Name + " 60 IN AAAA 2001:db8::1")
			fremd, _ := dns.NewRR("andere.example.com. 60 IN AAAA 2001:db8::bad")
			m.Answer = append(m.Answer, rr, fremd)
		}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	_, port, _ := net.SplitHostPort(pc.LocalAddr().String())
	a := &Aufloeser{Port: port, Zeitlimit: 300 * time.Millisecond,
		Nameserv: func(_ context.Context, n string) ([]string, error) {
			if n != "example.com." {
				return nil, errors.New("keine Zone")
			}
			return []string{"ns.example.com."}, nil
		},
		Adressen: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}}
	ctx := context.Background()
	if l, err := a.AAAA(ctx, "node.example.com"); err != nil || len(l) != 1 || l[0] != netip.MustParseAddr("2001:db8::1") {
		t.Fatal(l, err)
	}
	code.Store(dns.RcodeNameError)
	if l, err := a.AAAA(ctx, "node.example.com"); err != nil || len(l) != 0 {
		t.Fatal("NXDOMAIN:", l, err)
	}
	code.Store(dns.RcodeServerFailure)
	if _, err := a.AAAA(ctx, "node.example.com"); err == nil {
		t.Fatal("SERVFAIL muss ein Fehler sein")
	}
	auth.Store(false)
	code.Store(dns.RcodeSuccess)
	if _, err := a.AAAA(ctx, "node.example.com"); err == nil {
		t.Fatal("nicht autoritative Antwort muss abgelehnt werden")
	}
	_ = srv.Shutdown()
	if _, err := a.AAAA(ctx, "node.example.com"); err == nil {
		t.Fatal("Ausfall muss ein Fehler sein")
	}
}
