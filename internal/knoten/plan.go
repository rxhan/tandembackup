package knoten

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/smtp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tandembackup/internal/db"
	"tandembackup/internal/protokoll"
)

func jetztText() string { return strconv.FormatInt(time.Now().Unix(), 10) }

func (k *Knoten) zahlWert(name string) int64 {
	n, _ := strconv.ParseInt(k.DB.Wert(name), 10, 64)
	return n
}

// beauftragen legt einen Auftrag an, falls nicht schon derselbe wartet.
func (k *Knoten) beauftragen(geraet, art string) error {
	if !protokoll.GueltigeArt(art) {
		return errors.New("unbekannter Auftrag")
	}
	_, err := k.DB.Exec("INSERT INTO auftraege(geraet,art,erstellt) SELECT ?,?,? WHERE NOT EXISTS (SELECT 1 FROM auftraege WHERE geraet=? AND art=? AND geholt=0)",
		geraet, art, time.Now().Unix(), geraet, art)
	return err
}

func (k *Knoten) schleifePlan(ctx context.Context) {
	start := time.Now()
	for schlafe(ctx, time.Minute) {
		if err := k.planen(ctx, time.Now()); err != nil {
			slog.Error("Zeitplan", "fehler", err)
		}
		k.warnen(ctx, time.Now(), start)
	}
}

const tag = 24 * 3600

func (k *Knoten) planen(ctx context.Context, jetzt time.Time) error {
	e := k.E()
	l, err := k.DB.Geraete(ctx)
	if err != nil {
		return err
	}
	for _, g := range l {
		if !g.Verwaltung || g.Gesperrt || !g.Eingerichtet {
			continue
		}
		for _, a := range []struct {
			art  string
			tage int64
		}{{protokoll.Wartung, int64(e.WartungTage)}, {protokoll.Pruefung, 1}, {protokoll.TestRestore, 30}} {
			// Fällig ab der Wartungsstunde; ein verpasster Termin wird nachgeholt.
			letzter := max(k.zahlWert("ok_"+a.art+"_"+g.Repo), k.zahlWert("plan_"+a.art+"_"+g.Repo)-tag*a.tage+tag/4)
			if jetzt.Unix()-letzter < a.tage*tag-tag/4 {
				continue
			}
			if jetzt.Hour() != e.WartungStunde && jetzt.Unix()-letzter < a.tage*tag+tag/2 {
				continue
			}
			if letzter <= 0 && a.art != protokoll.Pruefung && g.Gesichert == 0 {
				continue
			}
			_ = k.DB.SetzeWert("plan_"+a.art+"_"+g.Repo, strconv.FormatInt(jetzt.Unix(), 10))
			if err := k.beauftragen(g.ID, a.art); err != nil {
				return err
			}
		}
	}
	if jetzt.Hour() == e.WartungStunde && jetzt.Unix()-k.zahlWert("gast_aufgeraeumt") > tag/2 && k.L.Bereit() == nil {
		_ = k.DB.SetzeWert("gast_aufgeraeumt", jetztText())
		if err := k.GastAufraeumen(ctx); err != nil {
			return err
		}
		k.belegungAbgleichen()
	}
	_, err = k.DB.Exec("DELETE FROM ereignisse WHERE zeit<?", jetzt.Unix()-400*tag)
	_, _ = k.DB.Exec("DELETE FROM auftraege WHERE geholt>0 AND erstellt<?", jetzt.Unix()-30*tag)
	return err
}

// warnen meldet vor allem, was ausgeblieben ist.
func (k *Knoten) warnen(ctx context.Context, jetzt, start time.Time) {
	e := k.E()
	if err := k.L.Bereit(); err != nil && e.AssistentFertig {
		k.ereignis("fehler", "speicher", err.Error()+".")
	}
	if e.Gekoppelt() && jetzt.Sub(start) > time.Hour {
		_, zuletzt := k.Peer()
		if zuletzt.IsZero() || jetzt.Sub(zuletzt) > time.Hour {
			k.taeglich("peer", "Der Node des Partners ist seit über einer Stunde nicht erreichbar.")
		}
	}
	grenze := jetzt.Unix() - int64(e.WarnStunden)*3600
	l, err := k.DB.Geraete(ctx)
	if err != nil {
		return
	}
	verwaltung := map[string]bool{}
	for _, g := range l {
		verwaltung[g.Repo] = verwaltung[g.Repo] || g.Verwaltung && !g.Gesperrt
		if g.Gesperrt {
			continue
		}
		erstellt := int64(0)
		_ = k.DB.QueryRow("SELECT erstellt FROM geraete WHERE id=?", g.ID).Scan(&erstellt)
		if max(g.Gesichert, erstellt) < grenze {
			k.taeglich("ausgeblieben_"+g.ID, "„"+g.Name+"“ hat seit "+dauer(jetzt.Unix()-max(g.Gesichert, erstellt))+" keine Sicherung geliefert.")
		} else if e.Gekoppelt() && g.Gesichert > 0 && g.Gesichert < grenze+int64(e.WarnStunden)*1800 && g.BeimPartner < g.Gesichert && max(g.BeimPartner, erstellt) < grenze {
			k.taeglich("partner_"+g.ID, "Die letzte Sicherung von „"+g.Name+"“ ist noch nicht beim Partner angekommen.")
		}
	}
	if limit := int64(e.GastLimitGB) * 1e9; limit > 0 {
		if b := k.gastBelegt(ctx); b > limit*9/10 {
			k.taeglich("gastlimit", fmt.Sprintf("Der Partner hat %d %% seines Platzes auf diesem Node belegt.", b*100/limit))
		}
	}
	if p, _ := k.Peer(); p.Limit > 0 && p.Belegt > p.Limit*9/10 {
		k.taeglich("peerlimit", fmt.Sprintf("Dein Platz beim Partner ist zu %d %% belegt.", p.Belegt*100/p.Limit))
	}
	for _, r := range func() []db.Repo { l, _ := k.DB.Repos(ctx, db.Eigene); return l }() {
		if ok := k.zahlWert("ok_testrestore_" + r.ID); ok > 0 && ok < jetzt.Unix()-45*tag {
			k.taeglich("testrestore_"+r.ID, "Seit über 45 Tagen gab es keine erfolgreiche Test-Wiederherstellung aus der Kopie beim Partner.")
		}
	}
}

func (k *Knoten) taeglich(schluessel, text string) {
	if time.Now().Unix()-k.zahlWert("gewarnt_"+schluessel) < tag {
		return
	}
	_ = k.DB.SetzeWert("gewarnt_"+schluessel, jetztText())
	k.ereignis("warnung", "ueberwachung", text)
}

func dauer(s int64) string {
	if s < 2*tag {
		return fmt.Sprintf("%d Stunden", s/3600)
	}
	return fmt.Sprintf("%d Tagen", s/tag)
}

// benachrichtigen sendet per Gotify und E-Mail.
func (k *Knoten) benachrichtigen(stufe, text string) {
	if err := k.benachrichtigung(stufe, text); err != nil {
		slog.Warn("Benachrichtigung nicht zugestellt", "fehler", err)
	}
}

func (k *Knoten) benachrichtigung(stufe, text string) error {
	e := k.E()
	var alle error
	titel := "TandemBackup " + e.Name + ": " + map[string]string{"warnung": "Warnung", "fehler": "Fehler", "info": "Hinweis"}[stufe]
	if e.GotifyURL != "" {
		if err := sendeGotify(e.GotifyURL, e.GotifyToken, titel, text, map[string]int{"fehler": 8, "warnung": 5, "info": 2}[stufe]); err != nil {
			alle = err
		}
	}
	if e.SMTPServer != "" {
		if err := sendeMail(e.SMTPServer, e.SMTPNutzer, e.SMTPPasswort, e.MailVon, e.MailAn, titel, text); err != nil {
			alle = errors.Join(alle, fmt.Errorf("E-Mail: %w", err))
		}
	}
	return alle
}

var (
	errNichtOeffentlich = errors.New("Der Gotify-Server hat keine öffentliche Adresse. Ziele im Heimnetz sind gesperrt")
	// Nicht öffentlich vergeben, von netip aber nicht als privat erkannt.
	gesperrteNetze = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("2002::/16")}
	gotifyErlaubt = oeffentlich // im Test ersetzt
)

func oeffentlich(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() && !slices.ContainsFunc(gesperrteNetze, func(n netip.Prefix) bool { return n.Contains(a) })
}

// nurOeffentlich prüft die Adresse, zu der wirklich verbunden wird. So hilft
// es auch nicht, einen DNS-Namen auf das Heimnetz zeigen zu lassen.
func nurOeffentlich(_, ziel string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(ziel)
	if err != nil || !gotifyErlaubt(a.Addr()) {
		return errNichtOeffentlich
	}
	return nil
}

// sendeGotify legt eine Nachricht an. Fehler enthalten weder Token noch Adresse.
func sendeGotify(server, token, titel, text string, prioritaet int) error {
	b, err := json.Marshal(map[string]any{"title": titel, "message": text, "priority": prioritaet})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(server, "/")+"/message", bytes.NewReader(b))
	if err != nil {
		return errors.New("Die Adresse des Gotify-Servers ist ungültig")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gotify-Key", token)
	// Einer Umleitung nicht folgen: Sie bekäme sonst den Token.
	tr := &http.Transport{DialContext: (&net.Dialer{Timeout: 15 * time.Second, Control: nurOeffentlich}).DialContext,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}
	c := &http.Client{Timeout: 20 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Do(req)
	if errors.Is(err, errNichtOeffentlich) {
		return errNichtOeffentlich
	}
	if err != nil {
		return errors.New("Der Gotify-Server ist nicht erreichbar")
	}
	defer r.Body.Close()
	var an struct {
		ID int64 `json:"id"`
	}
	switch s := r.StatusCode; {
	case s == http.StatusUnauthorized || s == http.StatusForbidden:
		return errors.New("Gotify lehnt den App-Token ab. Bitte in Gotify unter „Apps“ neu kopieren")
	case s >= 300 && s < 400:
		return errors.New("Der Gotify-Server leitet weiter. Bitte die endgültige Adresse eintragen")
	case s != http.StatusOK:
		return fmt.Errorf("Gotify nimmt die Nachricht nicht an (HTTP %d). Bitte die Adresse prüfen", s)
	case json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&an) != nil || an.ID == 0:
		return errors.New("Unter dieser Adresse antwortet kein Gotify-Server")
	}
	return nil
}

func sendeMail(server, nutzer, passwort, von, an, titel, text string) error {
	host, port, err := net.SplitHostPort(server)
	if err != nil {
		return err
	}
	d := &net.Dialer{Timeout: 15 * time.Second}
	tc := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	var c net.Conn
	if port == "465" {
		c, err = tls.DialWithDialer(d, "tcp", server, tc)
	} else {
		c, err = d.Dial("tcp", server)
	}
	if err != nil {
		return err
	}
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	m, err := smtp.NewClient(c, host)
	if err != nil {
		return err
	}
	defer m.Close()
	if port != "465" {
		if err := m.StartTLS(tc); err != nil {
			return fmt.Errorf("verschlüsselte Verbindung nicht möglich: %w", err)
		}
	}
	if nutzer != "" {
		if err := m.Auth(smtp.PlainAuth("", nutzer, passwort, host)); err != nil {
			return err
		}
	}
	if err := errors.Join(m.Mail(von), m.Rcpt(an)); err != nil {
		return err
	}
	w, err := m.Data()
	if err != nil {
		return err
	}
	var b bytes.Buffer
	sauber := strings.NewReplacer("\r", " ", "\n", " ")
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: =?utf-8?q?%s?=\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nDate: %s\r\n\r\n%s\r\n",
		sauber.Replace(von), sauber.Replace(an), kodiert(titel), time.Now().Format(time.RFC1123Z), text)
	if _, err := w.Write(b.Bytes()); err != nil {
		return err
	}
	return errors.Join(w.Close(), m.Quit())
}

func kodiert(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "=%02X", c)
		}
	}
	return b.String()
}

// UpdateURL setzt der Build auf die Release-Schnittstelle. Leer = keine Abfrage.
var UpdateURL string

func (k *Knoten) neueVersion(ctx context.Context) string {
	if UpdateURL == "" || !k.E().UpdateHinweis {
		return ""
	}
	if time.Now().Unix()-k.zahlWert("update_geprueft") > tag {
		_ = k.DB.SetzeWert("update_geprueft", jetztText())
		ctx, ab := context.WithTimeout(ctx, 5*time.Second)
		defer ab()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, UpdateURL, nil)
		if err != nil {
			return ""
		}
		if r, err := http.DefaultClient.Do(req); err == nil {
			defer r.Body.Close()
			var v struct {
				Tag string `json:"tag_name"`
			}
			if json.NewDecoder(r.Body).Decode(&v) == nil && len(v.Tag) < 30 {
				_ = k.DB.SetzeWert("update_version", strings.TrimPrefix(v.Tag, "v"))
			}
		}
	}
	if v := k.DB.Wert("update_version"); v != "" && v != k.Version {
		return v
	}
	return ""
}
