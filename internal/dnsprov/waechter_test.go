package dnsprov

import (
	"errors"
	"net/netip"
	"testing"
	"time"
)

func TestWaechter(t *testing.T) {
	a, b := netip.MustParseAddr("2001:db8::a"), netip.MustParseAddr("2001:db8::b")
	t0 := time.Unix(1e9, 0)
	aus := errors.New("DNS aus")
	var w Waechter
	pruef := func(name string, soll bool, eigene netip.Addr, dns []netip.Addr, err error, wann time.Time) {
		t.Helper()
		if w.Melden(eigene, dns, err, wann) != soll {
			t.Error(name)
		}
	}
	pruef("stimmt", false, a, []netip.Addr{a}, nil, t0)
	pruef("falsch", true, a, []netip.Addr{b}, nil, t0)
	pruef("DNS aus, noch nie gemeldet", true, a, nil, aus, t0)
	w.Gemeldet(a, t0)
	pruef("wartet auf Übernahme", false, a, []netip.Addr{b}, nil, t0.Add(time.Minute))
	pruef("erneut nach Wartezeit", true, a, []netip.Addr{b}, nil, t0.Add(3*time.Minute))
	pruef("DNS aus, schon gemeldet", false, a, nil, aus, t0.Add(time.Hour))
	pruef("Adresse neu", true, b, []netip.Addr{a}, nil, t0.Add(time.Second))
}
