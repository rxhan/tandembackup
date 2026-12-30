package knoten

import (
	"bytes"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"bruderbackup/internal/config"
)

const pw = "vier zufaellige Woerter"

func neuerKnoten(t *testing.T) *Knoten {
	t.Helper()
	k, err := Neu(t.TempDir(), t.TempDir(), "test", "eth0", 8443)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { k.DB.Close() })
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
