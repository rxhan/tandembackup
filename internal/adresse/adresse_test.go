package adresse

import (
	"net/netip"
	"strings"
	"testing"
)

func TestGegenstelle(t *testing.T) {
	ip := netip.MustParseAddr
	for name, f := range map[string]struct {
		in []netip.Addr
		ok bool
	}{
		"gültig":     {[]netip.Addr{ip("2001:db8::1")}, true},
		"leer":       {nil, false},
		"mehrere":    {[]netip.Addr{ip("2001:db8::1"), ip("2001:db8::2")}, false},
		"ULA":        {[]netip.Addr{ip("fd00::1")}, false},
		"link-local": {[]netip.Addr{ip("fe80::1")}, false},
		"loopback":   {[]netip.Addr{ip("::1")}, false},
		"multicast":  {[]netip.Addr{ip("ff02::1")}, false},
		"IPv4":       {[]netip.Addr{ip("192.0.2.1")}, false},
		"v4-mapped":  {[]netip.Addr{ip("::ffff:192.0.2.1")}, false},
	} {
		if _, err := Gegenstelle(f.in); (err == nil) != f.ok {
			t.Errorf("%s: err=%v", name, err)
		}
	}
}

const proc = `20010db8000a00000000000000000010 02 40 00 80 eth0
20010db8000a0000aaaabbbbccccdddd 02 40 00 01 eth0
20010db8000b00000000000000000010 02 40 00 20 eth0
fd000000000000000000000000000010 02 40 00 80 eth0
fe800000000000000000000000000010 02 40 20 80 eth0
20010db8000c00000000000000000010 03 40 00 80 eth1
`

func TestWaehlen(t *testing.T) {
	l, err := Lesen(strings.NewReader(proc), "eth0")
	if err != nil || len(l) != 5 {
		t.Fatal(len(l), err)
	}
	stabil := netip.MustParseAddr("2001:db8:a::10")
	a, w, err := Waehlen(l, stabil)
	if err != nil || w != "" || a != stabil {
		t.Fatal(a, w, err)
	}
	a, w, err = Waehlen(l, netip.MustParseAddr("2001:db8:a:0:aaaa:bbbb:cccc:dddd"))
	if err != nil || w == "" || a != stabil {
		t.Fatal("Privacy-Adresse muss warnen und darf nicht gewählt werden:", a, w, err)
	}
	if _, _, err = Waehlen(l[1:], stabil); err == nil {
		t.Fatal("ohne stabile Adresse muss ein Fehler kommen")
	}
}
