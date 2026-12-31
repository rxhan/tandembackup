package knoten

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"tandembackup/internal/config"
)

const pw = "vier zufaellige Woerter" //nolint:gosec // nur für Tests

func neuerKnoten(t *testing.T) *Knoten {
	t.Helper()
	k, err := Neu(t.TempDir(), t.TempDir(), "test", "eth0", 8443)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = k.DB.Close() })
	return k
}

type kunde struct {
	t    *testing.T
	c    *http.Client
	url  string
	csrf string
}

func neuerKunde(t *testing.T, s *httptest.Server) *kunde {
	j, _ := cookiejar.New(nil)
	return &kunde{t: t, url: s.URL, c: &http.Client{Jar: j, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}} //nolint:gosec // Testserver
}

func (k *kunde) ruf(methode, pfad, body string) (int, string) {
	k.t.Helper()
	r, _ := http.NewRequest(methode, k.url+pfad, strings.NewReader(body))
	r.Header.Set("X-CSRF", k.csrf)
	a, err := k.c.Do(r)
	if err != nil {
		k.t.Fatal(err)
	}
	defer a.Body.Close()
	b, _ := io.ReadAll(a.Body)
	if _, nach, ok := strings.Cut(string(b), `"csrf":"`); ok && pfad != "/api/ich" {
		k.csrf, _, _ = strings.Cut(nach, `"`)
	}
	return a.StatusCode, string(b)
}

func (k *kunde) soll(status int, methode, pfad, body string) string {
	k.t.Helper()
	s, b := k.ruf(methode, pfad, body)
	if s != status {
		k.t.Fatalf("%s %s: %d statt %d: %s", methode, pfad, s, status, b)
	}
	return b
}

func TestAnmeldung(t *testing.T) {
	k := neuerKnoten(t)
	s := httptest.NewTLSServer(k.Web(http.NotFoundHandler()))
	defer s.Close()
	a := neuerKunde(t, s)
	a.soll(401, "GET", "/api/status", "")
	a.soll(403, "POST", "/api/einrichten", `{"Code":"falsch","Passwort":"`+pw+`"}`)
	a.soll(200, "POST", "/api/einrichten", `{"Code":"`+k.Einmalcode()+`","Passwort":"`+pw+`"}`)
	a.soll(409, "POST", "/api/einrichten", `{"Code":"x","Passwort":"`+pw+`"}`)
	a.soll(200, "PATCH", "/api/einstellungen", `{"name":"Haus A"}`)
	csrf := a.csrf
	a.csrf = "falsch"
	a.soll(403, "PATCH", "/api/einstellungen", `{"name":"Boese"}`)
	a.csrf = csrf
	if k.E().Name != "Haus A" {
		t.Fatal("Änderung ohne CSRF-Token wirkte:", k.E().Name)
	}
	// Zweiter Faktor
	b := a.soll(200, "POST", "/api/totp", `{}`)
	_, nach, _ := strings.Cut(b, `"geheimnis":"`)
	geheim, _, _ := strings.Cut(nach, `"`)
	a.soll(400, "POST", "/api/totp", `{"Code":"000000"}`)
	c, _ := totp.GenerateCode(geheim, time.Now())
	a.soll(200, "POST", "/api/totp", `{"Code":"`+c+`"}`)
	k.versuche = versuche{}
	z := neuerKunde(t, s)
	z.soll(403, "POST", "/api/anmelden", `{"Passwort":"`+pw+`"}`)
	z.soll(200, "POST", "/api/anmelden", `{"Passwort":"`+pw+`","Code":"`+c+`"}`)
	// Ein neues Passwort meldet andere Sitzungen ab.
	z.soll(200, "POST", "/api/passwort", `{"Alt":"`+pw+`","Neu":"ganz anderes Passwort"}`)
	a.soll(401, "GET", "/api/einstellungen", "")
	z.soll(200, "POST", "/api/abmelden", "")
	z.soll(401, "GET", "/api/einstellungen", "")
	// Rate Limit gilt auch für das richtige Passwort.
	k.versuche = versuche{}
	for range 5 {
		z.soll(403, "POST", "/api/anmelden", `{"Passwort":"falsch"}`)
	}
	z.soll(429, "POST", "/api/anmelden", `{"Passwort":"ganz anderes Passwort","Code":"`+c+`"}`)
}

// Eine volle Stunde mit einer Lücke: alle Werte da, die Lücke bleibt leer.
func TestVerlauf(t *testing.T) {
	k, ctx := neuerKnoten(t), t.Context()
	jetzt := time.Now().Unix() / 60 * 60
	var roh []Punkt
	for z := jetzt - 3600; z < jetzt; z += rohTakt {
		if alter := jetzt - z; alter > 1200 && alter <= 1800 {
			continue
		}
		roh = append(roh, Punkt{Zeit: z, V: [4]float64{100, 0, 0, 40}, P: [4]float64{5, 6, 7, 8}})
	}
	if err := k.messwerteSchreiben(ctx, roh, map[string]int64{}); err != nil {
		t.Fatal(err)
	}
	k.ringLaden(ctx) // wie nach einem Neustart
	soll := 0
	for _, p := range roh {
		if p.Zeit >= time.Now().Unix()-3600 {
			soll++
		}
	}
	ring, _, ende := k.Abonnieren()
	ende()
	if n := len(ring); n < soll-1 || n > soll+1 || ring[0].V != roh[0].V || ring[n-1] != roh[299] {
		t.Fatalf("Ring: %d Punkte statt %d", n, soll)
	}
	k.mess.neu(Punkt{Zeit: jetzt + 1800})
	if r := k.mess.ring; r[0].Zeit < jetzt-1800 || len(r) < 100 {
		t.Fatalf("Ring nach Zeit gekürzt: %d Punkte ab %d", len(r), r[0].Zeit-jetzt)
	}
	for _, f := range []struct {
		von    int64
		stufe  int64
		anzahl int
	}{{jetzt - 3600, 10, 300}, {jetzt - 86400, 60, 50}} {
		s, w, err := k.Verlauf(ctx, f.von, jetzt)
		if err != nil || s != f.stufe || len(w["geraete_rein"]) != f.anzahl || len(w["frei"]) != f.anzahl {
			t.Fatalf("Verlauf: %d %d %v", s, len(w["geraete_rein"]), err)
		}
		for _, p := range w["geraete_rein"] {
			if alter := jetzt - int64(p[0]); p[1] != 100 || alter > 1200 && alter <= 1800 {
				t.Fatalf("falscher Wert %v", p)
			}
		}
	}
	// Alte Rohwerte verschwinden, Minutenwerte bleiben, danach Stundenwerte.
	if err := verdichten(k.DB, jetzt+2*tag); err != nil {
		t.Fatal(err)
	}
	var n10, n60, n3600 int
	_ = k.DB.QueryRow("SELECT SUM(stufe=10), SUM(stufe=60), SUM(stufe=3600) FROM messwerte WHERE reihe='frei'").Scan(&n10, &n60, &n3600)
	if n10 != 0 || n60 != 50 || n3600 == 0 {
		t.Fatal("Verdichtung", n10, n60, n3600)
	}
}

func TestKonfigurationSichern(t *testing.T) {
	k := neuerKnoten(t)
	if f, err := k.Aendern(t.Context(), func(e *config.Einstellungen) { e.Name = "Haus A" }); err != nil || len(f) > 0 {
		t.Fatal(f, err)
	}
	var b bytes.Buffer
	if err := k.konfigSichern(&b, pw); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b.Bytes(), []byte("Haus A")) {
		t.Fatal("Sicherung ist nicht verschlüsselt")
	}
	neu := t.TempDir()
	if KonfigLaden(neu, bytes.NewReader(b.Bytes()), "falsches Passwort") == nil {
		t.Fatal("falsches Passwort angenommen")
	}
	if _, err := os.Stat(filepath.Join(neu, "node.db")); err == nil {
		t.Fatal("trotz falschem Passwort geschrieben")
	}
	if err := KonfigLaden(neu, &b, pw); err != nil {
		t.Fatal(err)
	}
	n, err := Neu(neu, t.TempDir(), "test", "eth0", 8443)
	if err != nil || n.E().Name != "Haus A" {
		t.Fatal("nicht wiederhergestellt", err)
	}
	_ = n.DB.Close()
}

func TestBenachrichtigung(t *testing.T) {
	k := neuerKnoten(t)
	var web string
	gotifyErlaubt = func(netip.Addr) bool { return true }
	defer func() { gotifyErlaubt = oeffentlich }()
	h := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Title, Message string
			Priority       int
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		web = fmt.Sprintf("%s|%s|%s|%s|%d", r.URL.Path, r.Header.Get("X-Gotify-Key"), in.Title, in.Message, in.Priority)
		_, _ = io.WriteString(w, `{"id":7}`)
	}))
	defer h.Close()
	// Der Mailserver nutzt das Testzertifikat von httptest, dem dieser Lauf vertraut.
	zs := httptest.NewTLSServer(http.NotFoundHandler())
	defer zs.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: zs.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", ca)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	post := make(chan string, 1)
	go func() { // kleinster Mailserver
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r, daten, alles := bufio.NewReader(c), false, ""
		_, _ = io.WriteString(c, "220 test\r\n")
		for {
			z, err := r.ReadString('\n')
			if err != nil {
				return
			}
			alles += z
			switch {
			case daten && z == ".\r\n":
				daten = false
				post <- alles
				_, _ = io.WriteString(c, "250 ok\r\n")
			case daten:
			case strings.HasPrefix(z, "EHLO"):
				_, _ = io.WriteString(c, "250-test\r\n250 STARTTLS\r\n")
			case strings.HasPrefix(z, "STARTTLS"):
				_, _ = io.WriteString(c, "220 los\r\n")
				c = tls.Server(c, zs.TLS)
				r = bufio.NewReader(c)
			case strings.HasPrefix(z, "DATA"):
				daten = true
				_, _ = io.WriteString(c, "354 los\r\n")
			case strings.HasPrefix(z, "QUIT"):
				_, _ = io.WriteString(c, "221 tschuess\r\n")
				return
			default:
				_, _ = io.WriteString(c, "250 ok\r\n")
			}
		}
	}()
	if f, err := k.Aendern(t.Context(), func(e *config.Einstellungen) {
		e.Name, e.GotifyURL, e.GotifyToken, e.SMTPServer, e.MailVon, e.MailAn = "Haus A", h.URL+"/gotify/", "GEHEIM", l.Addr().String(), "a@example.com", "b@example.com"
	}); err != nil || len(f) > 0 {
		t.Fatal(f, err)
	}
	if err := k.benachrichtigung("warnung", "Text mit Ümlaut"); err != nil {
		t.Fatal(err)
	}
	if web != "/gotify/message|GEHEIM|TandemBackup Haus A: Warnung|Text mit Ümlaut|5" {
		t.Fatal("Gotify:", web)
	}
	if m := <-post; !strings.Contains(m, "RCPT TO:<b@example.com>") || !strings.Contains(m, "Subject:") {
		t.Fatal("Mail:", m)
	}
}

func TestGotifyFehler(t *testing.T) {
	gotifyErlaubt = func(netip.Addr) bool { return true }
	defer func() { gotifyErlaubt = oeffentlich }()
	zs := httptest.NewTLSServer(http.NotFoundHandler())
	defer zs.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: zs.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", ca)
	umgeleitet := false
	ziel := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { umgeleitet = true }))
	defer ziel.Close()
	for soll, f := range map[string]http.HandlerFunc{
		"lehnt den App-Token ab": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
		"HTTP 404":               http.NotFound,
		"kein Gotify-Server":     func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") },
		"leitet weiter": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, ziel.URL, http.StatusTemporaryRedirect)
		},
	} {
		h := httptest.NewTLSServer(f)
		if err := sendeGotify(h.URL, "GEHEIM", "t", "x", 5); err == nil || !strings.Contains(err.Error(), soll) || strings.Contains(err.Error(), "GEHEIM") {
			t.Error(soll, err)
		}
		h.Close()
	}
	if umgeleitet {
		t.Error("Token an das Ziel der Umleitung gesendet")
	}
}

func TestGotifyNurOeffentlich(t *testing.T) {
	erreicht := false
	h := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { erreicht = true }))
	defer h.Close()
	for _, u := range []string{h.URL, strings.Replace(h.URL, "127.0.0.1", "localhost", 1)} {
		if err := sendeGotify(u, "GEHEIM", "t", "x", 5); !errors.Is(err, errNichtOeffentlich) || erreicht {
			t.Error(u, err)
		}
	}
	for a, soll := range map[string]bool{"9.9.9.9": true, "2620:fe::fe": true, "192.168.1.2": false, "10.0.0.1": false, "172.31.0.2": false, "100.64.0.1": false,
		"169.254.1.1": false, "127.0.0.1": false, "::1": false, "fd00::1": false, "fe80::1": false, "::ffff:192.168.1.2": false, "64:ff9b::c0a8:102": false, "0.0.0.0": false} {
		if oeffentlich(netip.MustParseAddr(a)) != soll {
			t.Error(a)
		}
	}
}

func TestProtokollDerGeraete(t *testing.T) {
	k := neuerKnoten(t)
	s := httptest.NewServer(k.AdminAPI())
	defer s.Close()
	a := neuerKunde(t, s)
	z, err := k.geraetAnlegen(t.Context(), "", "pve", "proxmox")
	if err != nil {
		t.Fatal(err)
	}
	sende := func(f http.HandlerFunc, body string) int {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		r.SetBasicAuth(z.ID, z.Token)
		w := httptest.NewRecorder()
		f(w, r)
		return w.Code
	}
	for _, b := range []string{
		`{"art":"sicherung","plan":"VMs","ok":true,"start":100,"ende":151,"gelesen":14004000000,"gepackt":7000000}`,
		`{"art":"sicherung","plan":"VMs","ok":true,"start":200,"ende":251,"gelesen":14004000000,"gepackt":7000000}`,
		`{"art":"wiederherstellung","ok":true,"partner":true,"start":300,"ende":360}`,
		`{"art":"wiederherstellung","ok":false,"code":"verbindung","start":400,"ende":401}`,
	} {
		if c := sende(k.bericht, b); c != 200 {
			t.Fatal(c, b)
		}
	}
	if c := sende(k.bericht, `{"art":"loeschen","ok":true}`); c != 400 {
		t.Error("unbekannte Art angenommen:", c)
	}
	sende(k.melden, `{"version":"1"}`)
	sende(k.melden, `{"version":"2"}`)
	a.soll(400, "POST", "/api/geraete/"+z.ID+"/auftrag/wiederherstellung", "")
	a.soll(200, "PATCH", "/api/geraete/"+z.ID, `{"name":"pve1","gesperrt":true}`)
	a.soll(200, "DELETE", "/api/geraete/"+z.ID, "")
	b := a.soll(200, "GET", "/api/ereignisse", "")
	for text, n := range map[string]int{
		"Sicherung „VMs“ auf „pve“ erfolgreich: 14,0 GB gelesen, 7,0 MB neu gespeichert, Dauer 51 s": 2,
		"Wiederherstellung aus der Kopie beim Partner auf „pve“ erfolgreich: Dauer 1 min 0 s":        1,
		"Wiederherstellung vom eigenen Node auf „pve“ fehlgeschlagen":                                1,
		"Gerät „pve“ angemeldet":         1,
		"Agent auf „pve“ aktualisiert: ": 1,
		"Gerät „pve“ heißt jetzt „pve1“": 1,
		"Gerät „pve1“ gesperrt":          1,
		"Gerät „pve1“ entfernt":          1,
	} {
		if strings.Count(b, text) != n {
			t.Errorf("%q nicht %d-mal in %s", text, n, b)
		}
	}
	if b = a.soll(200, "GET", "/api/ereignisse?nur=warnungen", ""); strings.Contains(b, "erfolgreich") || !strings.Contains(b, "fehlgeschlagen") {
		t.Error(b)
	}
}
