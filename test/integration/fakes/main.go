// fakes ersetzt im Test den autoritativen Nameserver und die IONOS-API.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

type eintrag struct{ ID, Name, Typ, Wert string }

var (
	mu     sync.Mutex
	liste  []eintrag
	nr     int
	ip     = os.Getenv("FAKE_IP")
	pebble = os.Getenv("PEBBLE_IP")
	zonen  = map[string]string{"example.com": "z-a", "example.org": "z-b"}
	keys   = map[string]string{"prefix-a.secret-a": "example.com", "prefix-b.secret-b": "example.org"}
	tokens = map[string]string{"token-a": "node.example.com", "token-b": "node.example.org"}
)

func setze(name, typ string, werte ...string) {
	neu := liste[:0:0]
	for _, e := range liste {
		if e.Name != name || e.Typ != typ {
			neu = append(neu, e)
		}
	}
	for _, w := range werte {
		if w != "" {
			nr++
			neu = append(neu, eintrag{fmt.Sprintf("%08x-0000-0000-0000-000000000000", nr), name, typ, w})
		}
	}
	liste = neu
}

func dnsAntwort(w dns.ResponseWriter, q *dns.Msg) {
	mu.Lock()
	defer mu.Unlock()
	m := new(dns.Msg)
	m.SetReply(q)
	m.Authoritative = true
	f := q.Question[0]
	name := strings.ToLower(strings.TrimSuffix(f.Name, "."))
	add := func(typ, wert string) {
		if rr, err := dns.NewRR(fmt.Sprintf("%s 1 IN %s %s", f.Name, typ, wert)); err == nil {
			m.Answer = append(m.Answer, rr)
		}
	}
	typ := dns.TypeToString[f.Qtype]
	switch {
	case typ == "A" && (strings.HasSuffix(name, "ionos.com") || strings.HasPrefix(name, "ns.")):
		add("A", ip)
	case typ == "A" && name == "pebble":
		add("A", pebble)
	case typ == "NS" && zonen[name] != "":
		add("NS", "ns."+name+".")
	case typ == "SOA" && zonen[name] != "":
		add("SOA", "ns."+name+". x. 1 60 60 60 1")
	}
	for _, e := range liste {
		if e.Name == name && e.Typ == typ {
			if typ == "TXT" {
				add(typ, `"`+e.Wert+`"`)
			} else {
				add(typ, e.Wert)
			}
		}
	}
	_ = w.WriteMsg(m)
}

func api(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	defer mu.Unlock()
	antwort := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	pfad := strings.TrimPrefix(r.URL.Path, "/dns/v1/")
	if pfad == "dyndns" { // nutzte nur die Vorversion der Gruppe update
		host := tokens[r.URL.Query().Get("q")]
		if host == "" {
			antwort(401, nil)
			return
		}
		setze(host, "AAAA", r.URL.Query().Get("ipv6"))
		log.Println("dyndns", host, r.URL.Query().Get("ipv6"))
		antwort(200, nil)
		return
	}
	zone := keys[r.Header.Get("X-API-Key")]
	if zone == "" {
		antwort(401, nil)
		return
	}
	type z struct {
		Name string `json:"name"`
		ID   string `json:"id"`
		Typ  string `json:"type"`
	}
	id := "11111111-1111-1111-1111-111111111111"
	t := strings.Split(pfad, "/")
	switch {
	case r.Method == "GET" && pfad == "zones":
		antwort(200, []z{{zone, id, "NATIVE"}})
	case r.Method == "GET" && len(t) == 2:
		type rec struct {
			Name    string `json:"name"`
			Typ     string `json:"type"`
			Content string `json:"content"`
			ID      string `json:"id"`
		}
		var recs []rec
		for _, e := range liste {
			if e.Name == r.URL.Query().Get("recordName") && e.Typ == r.URL.Query().Get("recordType") {
				if e.Typ == "TXT" {
					e.Wert = `"` + e.Wert + `"`
				}
				recs = append(recs, rec{e.Name, e.Typ, e.Wert, e.ID})
			}
		}
		antwort(200, map[string]any{"name": zone, "id": id, "records": recs})
	case r.Method == "POST" && len(t) == 3:
		var in []struct{ Name, Type, Content string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in) != 1 {
			antwort(400, nil)
			return
		}
		nr++
		liste = append(liste, eintrag{fmt.Sprintf("%08x-0000-0000-0000-000000000000", nr), in[0].Name, in[0].Type, in[0].Content})
		log.Println("record", in[0].Name, in[0].Type)
		antwort(201, in)
	case r.Method == "PUT" && len(t) == 4:
		var in struct{ Content string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Content == "" {
			antwort(400, nil)
			return
		}
		for i := range liste {
			if liste[i].ID == t[3] {
				liste[i].Wert = in.Content
				log.Println("record geändert", liste[i].Name, liste[i].Typ)
				antwort(200, nil)
				return
			}
		}
		antwort(404, nil)
	case r.Method == "DELETE" && len(t) == 4:
		for i, e := range liste {
			if e.ID == t[3] {
				liste = append(liste[:i:i], liste[i+1:]...)
				log.Println("record gelöscht", e.Name, e.Typ)
				break
			}
		}
		antwort(200, nil)
	default:
		antwort(404, nil)
	}
}

func zertifikat() tls.Certificate {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	t := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test"}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		DNSNames: []string{"api.hosting.ionos.com", "ipv4.api.hosting.ionos.com"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &k.PublicKey, k)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("/tmp/ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		log.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
}

func main() {
	dns.HandleFunc(".", dnsAntwort)
	for _, n := range []string{"udp", "tcp"} {
		go func() { log.Fatal((&dns.Server{Addr: ":53", Net: n}).ListenAndServe()) }()
	}
	// Steuerung für den Test: /setze?name=…&aaaa=…&aaaa=…
	http.HandleFunc("/setze", func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		setze(r.URL.Query().Get("name"), "AAAA", r.URL.Query()["aaaa"]...)
	})
	http.HandleFunc("/liste", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		for _, e := range liste {
			_, _ = fmt.Fprintln(w, e.Name, e.Typ, e.Wert)
		}
	})
	http.HandleFunc("POST /message", func(w http.ResponseWriter, r *http.Request) { // Gotify
		var in struct {
			Title, Message string
			Priority       int
		}
		if r.Header.Get("X-Gotify-Key") != "app-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Message == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"id":1}`))
	})
	l, err := net.Listen("tcp", ":443")
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(api), ReadHeaderTimeout: 5 * time.Second, TLSConfig: &tls.Config{Certificates: []tls.Certificate{zertifikat()}, MinVersion: tls.VersionTLS12}}
	go func() { log.Fatal(srv.ServeTLS(l, "", "")) }()
	log.Println("bereit")
	log.Fatal((&http.Server{Addr: ":8000", ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}
