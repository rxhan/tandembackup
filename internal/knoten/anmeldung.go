package knoten

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/argon2"
)

const (
	sitzungDauer = 12 * time.Hour
	keksName     = "__Host-tb"
)

// argon nutzt Argon2id. 32 MiB sind auch auf einem Pi mit 2 GB vertretbar.
func argon(passwort string, salz []byte) []byte {
	return argon2.IDKey([]byte(passwort), salz, 3, 32*1024, 2, 32)
}

func passwortHash(p string) string {
	s := make([]byte, 16)
	_, _ = rand.Read(s)
	return base64.StdEncoding.EncodeToString(s) + "$" + base64.StdEncoding.EncodeToString(argon(p, s))
}

func passwortStimmt(gespeichert, p string) bool {
	a, b, ok := strings.Cut(gespeichert, "$")
	salz, e1 := base64.StdEncoding.DecodeString(a)
	soll, e2 := base64.StdEncoding.DecodeString(b)
	return ok && e1 == nil && e2 == nil && subtle.ConstantTimeCompare(argon(p, salz), soll) == 1
}

// versuche begrenzt Fehlversuche je Absender und insgesamt.
type versuche struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

func (v *versuche) erlaubt(wer string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[string][]time.Time{}
	}
	jetzt := time.Now()
	for _, s := range []struct {
		wer string
		max int
	}{{wer, 5}, {"alle", 30}} {
		l := v.m[s.wer][:0]
		for _, t := range v.m[s.wer] {
			if jetzt.Sub(t) < time.Minute {
				l = append(l, t)
			}
		}
		if v.m[s.wer] = l; len(l) >= s.max {
			return false
		}
	}
	v.m[wer], v.m["alle"] = append(v.m[wer], jetzt), append(v.m["alle"], jetzt)
	if len(v.m) > 1000 {
		v.m = map[string][]time.Time{"alle": v.m["alle"]}
	}
	return true
}

func (v *versuche) ok(wer string) {
	v.mu.Lock()
	delete(v.m, wer)
	v.mu.Unlock()
}

func absender(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if ip := net.ParseIP(h); ip != nil && ip.To4() == nil {
		return ip.Mask(net.CIDRMask(64, 128)).String() // ein Haushalt = ein /64
	}
	return h
}

// Einmalcode liefert beim ersten Start den Code für das Container-Log.
func (k *Knoten) Einmalcode() string {
	if k.DB.Wert("passwort") != "" {
		return ""
	}
	if k.einmalcode == "" {
		z := zufall()
		k.einmalcode = z[:4] + "-" + z[4:8] + "-" + z[8:12]
	}
	return k.einmalcode
}

func (k *Knoten) sitzung(w http.ResponseWriter) (csrf string, err error) {
	t, csrf := zufall(), zufall()
	_, _ = k.DB.Exec("DELETE FROM sitzungen WHERE ablauf<?", time.Now().Unix())
	if _, err := k.DB.Exec("INSERT INTO sitzungen VALUES(?,?,?)", hash(t), csrf, time.Now().Add(sitzungDauer).Unix()); err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{Name: keksName, Value: t, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(sitzungDauer.Seconds())})
	return csrf, nil
}

func (k *Knoten) angemeldet(r *http.Request) (csrf string, ok bool) {
	c, err := r.Cookie(keksName)
	if err != nil {
		return "", false
	}
	err = k.DB.QueryRow("SELECT csrf FROM sitzungen WHERE hash=? AND ablauf>?", hash(c.Value), time.Now().Unix()).Scan(&csrf)
	return csrf, err == nil
}

// geschuetzt verlangt Anmeldung, bei Änderungen zusätzlich das CSRF-Token.
func (k *Knoten) geschuetzt(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		csrf, ok := k.angemeldet(r)
		if !ok {
			fehler(w, http.StatusUnauthorized, "Bitte anmelden")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !gleich(csrf, r.Header.Get("X-CSRF")) {
			fehler(w, http.StatusForbidden, "Die Sitzung ist abgelaufen. Bitte Seite neu laden.")
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (k *Knoten) anmeldeAPI(m *http.ServeMux) {
	m.HandleFunc("GET /api/ich", func(w http.ResponseWriter, r *http.Request) {
		csrf, ok := k.angemeldet(r)
		sendeJSON(w, map[string]any{"angemeldet": ok, "csrf": csrf, "neu": k.DB.Wert("passwort") == "", "totp": k.DB.Wert("totp") != ""})
	})
	m.HandleFunc("POST /api/einrichten", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Code, Passwort string }
		if !k.versuche.erlaubt(absender(r)) {
			fehler(w, http.StatusTooManyRequests, "Zu viele Versuche. Bitte eine Minute warten.")
			return
		}
		if !liesJSON(w, r, &in) {
			return
		}
		c := k.Einmalcode()
		if c == "" {
			fehler(w, http.StatusConflict, "Der Zugang ist schon eingerichtet.")
			return
		}
		if !gleich(c, strings.TrimSpace(strings.ToLower(in.Code))) {
			fehler(w, http.StatusForbidden, "Der Einmalcode stimmt nicht. Er steht im Container-Log: docker compose logs node")
			return
		}
		if err := passwortOK(in.Passwort); err != nil {
			fehler(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := k.DB.SetzeWert("passwort", passwortHash(in.Passwort)); err != nil {
			fehler(w, http.StatusInternalServerError, "Speichern fehlgeschlagen")
			return
		}
		k.antwortSitzung(w)
	})
	m.HandleFunc("POST /api/anmelden", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Passwort, Code string }
		if !k.versuche.erlaubt(absender(r)) {
			fehler(w, http.StatusTooManyRequests, "Zu viele Versuche. Bitte eine Minute warten.")
			return
		}
		if !liesJSON(w, r, &in) {
			return
		}
		ok := passwortStimmt(k.DB.Wert("passwort"), in.Passwort)
		if s := k.DB.Wert("totp"); s != "" {
			ok = totp.Validate(in.Code, s) && ok
		}
		if !ok {
			k.DB.Ereignis("warnung", "anmeldung", "Fehlgeschlagene Anmeldung von "+absender(r)) // höchstens stündlich, ohne Benachrichtigung
			fehler(w, http.StatusForbidden, "Passwort oder Code ist falsch.")
			return
		}
		k.versuche.ok(absender(r))
		k.vermerk("info", "anmeldung", "Anmeldung von "+absender(r))
		k.antwortSitzung(w)
	})
}

func (k *Knoten) antwortSitzung(w http.ResponseWriter) {
	csrf, err := k.sitzung(w)
	if err != nil {
		fehler(w, http.StatusInternalServerError, "Anmeldung fehlgeschlagen")
		return
	}
	sendeJSON(w, map[string]string{"csrf": csrf})
}

func passwortOK(p string) error {
	if len([]rune(p)) < 12 {
		return errors.New("Bitte mindestens 12 Zeichen verwenden, z. B. vier zufällige Wörter.")
	}
	if len(p) > 200 {
		return errors.New("Das Passwort ist zu lang.")
	}
	return nil
}

// kontoAPI läuft hinter der Anmeldung.
func (k *Knoten) kontoAPI(m *http.ServeMux) {
	m.HandleFunc("POST /api/abmelden", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(keksName); err == nil {
			_, _ = k.DB.Exec("DELETE FROM sitzungen WHERE hash=?", hash(c.Value))
		}
		http.SetCookie(w, &http.Cookie{Name: keksName, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	})
	m.HandleFunc("POST /api/passwort", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Alt, Neu string }
		if !liesJSON(w, r, &in) {
			return
		}
		if !passwortStimmt(k.DB.Wert("passwort"), in.Alt) {
			fehler(w, http.StatusForbidden, "Das bisherige Passwort stimmt nicht.")
			return
		}
		if err := passwortOK(in.Neu); err != nil {
			fehler(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = k.DB.Exec("DELETE FROM sitzungen")
		_ = k.DB.SetzeWert("passwort", passwortHash(in.Neu))
		k.vermerk("info", "anmeldung", "Passwort der Weboberfläche geändert")
		k.antwortSitzung(w)
	})
	// Zwei Schritte: erst Geheimnis erzeugen, dann mit einem Code bestätigen.
	m.HandleFunc("POST /api/totp", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Code string
			Aus  bool
		}
		if !liesJSON(w, r, &in) {
			return
		}
		switch {
		case in.Aus:
			_ = k.DB.SetzeWert("totp", "")
			k.vermerk("info", "anmeldung", "Zweiter Faktor ausgeschaltet")
		case in.Code == "":
			s, err := totp.Generate(totp.GenerateOpts{Issuer: "TandemBackup", AccountName: "admin"})
			if err != nil {
				fehler(w, http.StatusInternalServerError, "Fehler")
				return
			}
			_ = k.DB.SetzeWert("totp_neu", s.Secret())
			sendeJSON(w, map[string]string{"url": s.URL(), "geheimnis": s.Secret()})
		default:
			s := k.DB.Wert("totp_neu")
			if s == "" || !totp.Validate(in.Code, s) {
				fehler(w, http.StatusBadRequest, "Der Code stimmt nicht. Bitte die Uhrzeit des Handys prüfen und erneut versuchen.")
				return
			}
			_ = k.DB.SetzeWert("totp", s)
			_ = k.DB.SetzeWert("totp_neu", "")
			k.vermerk("info", "anmeldung", "Zweiter Faktor eingeschaltet")
		}
	})
}

// PasswortZuruecksetzen ist für die Kommandozeile auf dem Host gedacht.
func (k *Knoten) PasswortZuruecksetzen() error {
	_, err := k.DB.Exec("DELETE FROM sitzungen")
	return errors.Join(err, k.DB.SetzeWert("passwort", ""), k.DB.SetzeWert("totp", ""))
}
