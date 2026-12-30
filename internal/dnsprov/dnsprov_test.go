package dnsprov

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestSetzeAAAA(t *testing.T) {
	code, got := 200, ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RawQuery
		w.WriteHeader(code)
	}))
	a := netip.MustParseAddr("2001:db8::1")
	i := Ionos{UpdateURL: s.URL + "/dns/v1/dyndns?q=GEHEIM"}
	if err := i.SetzeAAAA(context.Background(), a); err != nil || got != "ipv6=2001%3Adb8%3A%3A1&q=GEHEIM" {
		t.Fatal(got, err)
	}
	for _, code = range []int{401, 429, 500} {
		if err := i.SetzeAAAA(context.Background(), a); err == nil || strings.Contains(err.Error(), "GEHEIM") {
			t.Fatal(code, err)
		}
	}
	s.Close()
	if err := i.SetzeAAAA(context.Background(), a); err == nil || strings.Contains(err.Error(), "GEHEIM") {
		t.Fatal("Verbindungsfehler:", err)
	}
	if err := (Ionos{}).SetzeAAAA(context.Background(), a); !errors.Is(err, ErrNichtEingerichtet) {
		t.Fatal(err)
	}
}
