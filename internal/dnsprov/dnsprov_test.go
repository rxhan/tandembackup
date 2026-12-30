package dnsprov

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

type um func(*http.Request) (*http.Response, error)

func (f um) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// ionos antwortet wie die DNS-API und notiert jede Änderung.
func ionos(t *testing.T, code int, records string) (Ionos, *[]string) {
	t.Helper()
	var l []string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "p.GEHEIM" || r.URL.Host != "api.hosting.ionos.com" || r.URL.Scheme != "https" {
			t.Error("falsche Anfrage", r.URL)
		}
		pfad := strings.TrimPrefix(r.URL.Path, "/dns/v1/zones")
		switch {
		case code != 200:
			w.WriteHeader(code)
		case r.Method == "GET" && pfad == "":
			fmt.Fprint(w, `[{"name":"example.com","id":"z1"},{"name":"tief.example.com","id":"z2"},{"name":"le.com","id":"z3"}]`)
		case r.Method == "GET":
			if r.URL.Query().Get("recordName") == "" || r.URL.Query().Get("recordType") != "AAAA" {
				t.Error("Filter fehlt")
			}
			fmt.Fprintf(w, `{"records":[%s]}`, records)
		default:
			var k any
			if r.Body != nil {
				_ = json.NewDecoder(r.Body).Decode(&k)
			}
			b, _ := json.Marshal(k)
			l = append(l, r.Method+" "+pfad+" "+string(b))
		}
	})
	return Ionos{Prefix: "p", Secret: "GEHEIM", Client: &http.Client{Transport: um(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result(), nil
	})}}, &l
}

func TestSetzeAAAA(t *testing.T) {
	a := netip.MustParseAddr("2001:db8::1")
	rec := func(id, name, typ, wert string, aus bool) string {
		return fmt.Sprintf(`{"id":%q,"name":%q,"type":%q,"content":%q,"disabled":%v}`, id, name, typ, wert, aus)
	}
	n := "node.example.com"
	put := `{"content":"2001:db8::1","disabled":false,"prio":0,"ttl":60}`
	neu := func(name string) string {
		return `[{"content":"2001:db8::1","disabled":false,"name":"` + name + `","prio":0,"ttl":60,"type":"AAAA"}]`
	}
	for titel, f := range map[string]struct {
		name, records string
		soll          []string
	}{
		"neu":                       {n, "", []string{"POST /z1/records " + neu(n)}},
		"längste passende Zone":     {"node.tief.example.com", "", []string{"POST /z2/records " + neu("node.tief.example.com")}},
		"geändert":                  {n, rec("r1", n, "AAAA", "2001:db8::9", false), []string{"PUT /z1/records/r1 " + put}},
		"abgeschaltet":              {n, rec("r1", n, "AAAA", "2001:db8::1", true), []string{"PUT /z1/records/r1 " + put}},
		"stimmt, andere Schreibung": {n, rec("r1", n, "AAAA", "2001:0db8:0:0:0:0:0:1", false), nil},
		"doppelt":                   {n, rec("r1", n, "AAAA", "2001:db8::1", false) + "," + rec("r2", n, "AAAA", "2001:db8::2", false), []string{"DELETE /z1/records/r2 null"}},
		"fremde bleiben":            {n, rec("r1", "www.example.com", "AAAA", "2001:db8::9", false) + "," + rec("r2", n, "A", "192.0.2.1", false), []string{"POST /z1/records " + neu(n)}},
	} {
		i, l := ionos(t, 200, f.records)
		if err := i.SetzeAAAA(context.Background(), f.name, a); err != nil || !reflect.DeepEqual(*l, f.soll) {
			t.Errorf("%s: %v\n ist  %q\n soll %q", titel, err, *l, f.soll)
		}
	}
	i, l := ionos(t, 200, "")
	if err := i.SetzeAAAA(context.Background(), "node.example.org", a); err == nil || len(*l) > 0 {
		t.Error("fremde Domain angenommen")
	}
	for _, code := range []int{400, 401, 404, 429, 500} {
		i, _ := ionos(t, code, "")
		if err := i.SetzeAAAA(context.Background(), n, a); err == nil || strings.Contains(err.Error(), "GEHEIM") {
			t.Error(code, err)
		}
	}
	i.Client.Transport = um(func(*http.Request) (*http.Response, error) { return nil, errors.New("GEHEIM") })
	if err := i.SetzeAAAA(context.Background(), n, a); err == nil || strings.Contains(err.Error(), "GEHEIM") {
		t.Error("Verbindungsfehler:", err)
	}
	if err := (Ionos{}).SetzeAAAA(context.Background(), n, a); !errors.Is(err, ErrNichtEingerichtet) {
		t.Error(err)
	}
}
