// Package agent läuft auf dem zu sichernden Gerät. Nur er kennt Passwort,
// Pfade und Dateinamen.
package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"tandembackup/internal/protokoll"
)

// Plan ist ein Sicherungsplan. Er bleibt vollständig auf dem Gerät.
type Plan struct {
	Name         string   `json:"name"`
	Art          string   `json:"art"` // dateien oder proxmox
	Pfade        []string `json:"pfade"`
	Ausschluesse []string `json:"ausschluesse"`
	Gaeste       []string `json:"gaeste"` // VM-IDs, leer = alle
	Zeit         string   `json:"zeit"`   // HH:MM
	Aktiv        bool     `json:"aktiv"`
	// Umgekehrt benannt, damit Pläne älterer Versionen weiter nachholen.
	NichtNachholen bool `json:"nicht_nachholen"`
}

// Zustand liegt nur für den Dienst lesbar auf dem Gerät.
type Zustand struct {
	Name          string              `json:"name"`
	Host          string              `json:"host"` // Name des Nodes mit Port
	Adressen      []string            `json:"adressen"`
	Zugang        protokoll.Zugang    `json:"zugang"`
	RepoBereit    bool                `json:"repo_bereit"`
	Pruefcode     string              `json:"pruefcode"`
	Bestaetigt    bool                `json:"bestaetigt"`
	Verwaltung    bool                `json:"verwaltung"`
	Behalten      string              `json:"behalten"`
	SignKey       []byte              `json:"sign_key"`
	Plaene        []Plan              `json:"plaene"`
	Letzte        map[string]int64    `json:"letzte"`  // Plan → letzter Erfolg
	Versuch       map[string]int64    `json:"versuch"` // Plan → letzter Versuch
	Bekannt       map[string]bool     `json:"bekannt"` // Snapshots nach der letzten Wartung
	Geloescht     map[string]bool     `json:"geloescht"`
	Akzeptiert    map[string]bool     `json:"akzeptiert"` // geprüfte Auffälligkeiten
	UpdateAuto    bool                `json:"update_automatisch"`
	UpdateVon     string              `json:"update_von"` // Version, die gerade ersetzt wird
	UpdateVersuch int64               `json:"update_versuch"`
	Offen         []protokoll.Bericht `json:"offen"` // noch nicht zugestellte Berichte
}

// Protokollzeile ist eine lokale Meldung, darf Pfade enthalten.
type Protokollzeile struct {
	Zeit int64  `json:"zeit"`
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

// Agent ist der laufende Dienst.
type Agent struct {
	Ordner  string
	Version string
	Restic  string

	mu          sync.Mutex
	z           Zustand
	arbeit      sync.Mutex // immer nur eine restic-Aufgabe
	senden      sync.Mutex // Berichte einzeln nacheinander
	laeuft      Lauf
	log         []Protokollzeile
	logZeilen   int              // in der Datei
	wartet      map[string]int64 // Plan → Termin, der auf den Node wartet
	client      *http.Client
	proxy       string // http://127.0.0.1:port/geheim
	geheim      string
	fenster     string
	kontakt     int64
	nodeFehler  string
	erfolge     map[string]int   // Plan → gelungene Sicherungen seit dem Start
	vorgemerkt  map[string]int64 // Plan → Termin, den eine andere Aufgabe aufhält
	neueVersion string           // Hinweis des Nodes
	Takt        time.Duration
}

// Lauf beschreibt die aktuelle Aufgabe für die lokale Oberfläche.
type Lauf struct {
	Aktiv   bool    `json:"aktiv"`
	Was     string  `json:"was"`
	Anteil  float64 `json:"anteil"`
	Beginn  int64   `json:"beginn"`
	Details string  `json:"details"`
}

func zufall(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Neu lädt den Zustand oder legt ihn an.
func Neu(ordner, version string) (*Agent, error) {
	if err := schutzOrdner(ordner); err != nil {
		return nil, fmt.Errorf("Ordner %s: %w", ordner, err)
	}
	a := &Agent{Ordner: ordner, Version: version, Restic: findeRestic(), geheim: zufall(20), Takt: 30 * time.Second}
	if d, err := time.ParseDuration(os.Getenv("TB_AGENT_TAKT")); err == nil && d >= time.Second {
		a.Takt = d
	}
	b, err := os.ReadFile(a.datei("agent.json"))
	if err == nil {
		err = json.Unmarshal(b, &a.z)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, m := range []*map[string]int64{&a.z.Letzte, &a.z.Versuch} {
		if *m == nil {
			*m = map[string]int64{}
		}
	}
	for _, m := range []*map[string]bool{&a.z.Bekannt, &a.z.Geloescht, &a.z.Akzeptiert} {
		if *m == nil {
			*m = map[string]bool{}
		}
	}
	if len(a.z.SignKey) == 0 {
		_, k, err := ed25519.GenerateKey(nil)
		if err != nil {
			return nil, err
		}
		a.z.SignKey, a.z.Behalten = k, "1y"
		if a.z.Name, _ = os.Hostname(); a.z.Name == "" {
			a.z.Name = "geraet"
		}
	}
	t := &http.Transport{DialContext: a.waehle, MaxIdleConnsPerHost: 16, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, IdleConnTimeout: time.Minute, ResponseHeaderTimeout: 3 * time.Minute}
	a.client = &http.Client{Transport: t}
	a.ladeProtokoll()
	return a, a.speichern()
}

func (a *Agent) datei(n string) string { return filepath.Join(a.Ordner, n) }

func (a *Agent) lies() Zustand {
	a.mu.Lock()
	defer a.mu.Unlock()
	z := a.z // Maps kopieren: Aufgaben schreiben parallel
	z.Letzte, z.Versuch = maps.Clone(z.Letzte), maps.Clone(z.Versuch)
	z.Bekannt, z.Geloescht, z.Akzeptiert = maps.Clone(z.Bekannt), maps.Clone(z.Geloescht), maps.Clone(z.Akzeptiert)
	return z
}

func (a *Agent) aendere(f func(*Zustand)) error {
	a.mu.Lock()
	f(&a.z)
	a.mu.Unlock()
	return a.speichern()
}

func (a *Agent) speichern() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	b, err := json.MarshalIndent(a.z, "", " ")
	if err != nil {
		return err
	}
	return schreibeSicher(a.datei("agent.json"), b)
}

func schreibeSicher(ziel string, b []byte) error {
	f, err := os.OpenFile(ziel+".neu", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(ziel+".neu", ziel)
}

// waehle verbindet zuerst mit der gemerkten Adresse im Heimnetz und nutzt DNS
// nur ersatzweise. Das Zertifikat wird immer gegen den Namen geprüft.
func (a *Agent) waehle(ctx context.Context, netz, ziel string) (net.Conn, error) {
	_, port, err := net.SplitHostPort(ziel)
	if err != nil {
		return nil, err
	}
	var letzter error
	for _, ip := range a.lies().Adressen {
		c, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, netz, net.JoinHostPort(ip, port))
		if err == nil {
			return c, nil
		}
		letzter = err
	}
	c, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, netz, ziel)
	if err != nil {
		return nil, errors.Join(letzter, err)
	}
	return c, nil
}

func (a *Agent) ruf(ctx context.Context, methode, pfad string, rein, raus any) error {
	return a.rufMit(ctx, a.lies(), methode, pfad, rein, raus)
}

func (a *Agent) rufMit(ctx context.Context, z Zustand, methode, pfad string, rein, raus any) error {
	if z.Host == "" {
		return errors.New("noch nicht mit einem Node gekoppelt")
	}
	var b bytes.Buffer
	if rein != nil {
		if err := json.NewEncoder(&b).Encode(rein); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, methode, "https://"+z.Host+pfad, &b)
	if err != nil {
		return err
	}
	if z.Zugang.ID != "" {
		req.SetBasicAuth(z.Zugang.ID, z.Zugang.Token)
	}
	r, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("Node nicht erreichbar: %w", err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t, _ := io.ReadAll(io.LimitReader(r.Body, 500))
		return errors.New(strings.TrimSpace(string(t)))
	}
	if raus == nil {
		return nil
	}
	return json.NewDecoder(r.Body).Decode(raus)
}

var hostRE = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]{2,5})?$`)

// nodeName prüft den Namen des Nodes und ergänzt den üblichen Port.
func nodeName(host string) (string, error) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(host), "https://"), "/"))
	if !hostRE.MatchString(host) {
		return "", errors.New("Bitte den Namen des Nodes eingeben, z. B. node.example.com:8443")
	}
	if !strings.Contains(host, ":") {
		host += ":8443"
	}
	return host, nil
}

// NeueAdresse übernimmt den neuen Namen des Nodes, wenn er dieses Gerät dort
// kennt. Das Zertifikat wird dabei gegen den neuen Namen geprüft.
func (a *Agent) NeueAdresse(ctx context.Context, host string) error {
	host, err := nodeName(host)
	if err != nil {
		return err
	}
	z := a.lies()
	if z.Zugang.ID == "" {
		return errors.New("Dieses Gerät ist noch nicht gekoppelt")
	}
	z.Host = host
	if err := a.rufMit(ctx, z, http.MethodGet, "/agent/snapshotzeiten", nil, nil); err != nil {
		return err
	}
	return a.aendere(func(z *Zustand) { z.Host = host })
}

// Koppeln meldet dieses Gerät beim eigenen Node an.
func (a *Agent) Koppeln(ctx context.Context, host, ip, code, name string) error {
	host, err := nodeName(host)
	if err != nil {
		return err
	}
	if ip != "" && net.ParseIP(ip) == nil {
		return errors.New("Die IP-Adresse ist ungültig")
	}
	if a.lies().Zugang.ID != "" {
		return errors.New("Dieses Gerät ist schon gekoppelt")
	}
	if name == "" {
		name = a.lies().Name
	}
	if err := a.aendere(func(z *Zustand) {
		z.Host, z.Adressen = host, nil
		if ip != "" {
			z.Adressen = []string{ip}
		}
	}); err != nil {
		return err
	}
	var zg protokoll.Zugang
	if err := a.ruf(ctx, http.MethodPost, "/agent/koppeln", protokoll.Kopplung{Code: code, Name: name, System: system()}, &zg); err != nil {
		_ = a.aendere(func(z *Zustand) { z.Host = "" })
		return err
	}
	return a.aendere(func(z *Zustand) { z.Zugang, z.Name = zg, name })
}

var passwortAlphabet = base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)

// neuesPasswort hat 160 Bit und lässt sich gut abtippen.
func neuesPasswort() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	var t []string
	for g := range slices.Chunk([]byte(passwortAlphabet.EncodeToString(b)), 4) {
		t = append(t, string(g))
	}
	return strings.Join(t, "-")
}

// Einrichten legt das Repository an oder tritt einem vorhandenen bei. Das
// Passwort verlässt das Gerät dabei nie.
func (a *Agent) Einrichten(ctx context.Context, passwort string) error {
	z := a.lies()
	if z.Zugang.ID == "" {
		return errors.New("Bitte zuerst koppeln")
	}
	if z.RepoBereit {
		return errors.New("Das Repository ist schon eingerichtet")
	}
	a.arbeit.Lock()
	defer a.arbeit.Unlock()
	neu := passwort == ""
	if neu {
		passwort = neuesPasswort()
	}
	passwort = strings.TrimSpace(passwort)
	if err := schreibeSicher(a.datei("passwort"), []byte(passwort+"\n")); err != nil {
		return err
	}
	fehl := func(err error) error { return errors.Join(err, os.Remove(a.datei("passwort"))) }
	if neu {
		if _, err := a.restic(ctx, eigener, nil, "init"); err != nil {
			if _, da := a.restic(ctx, eigener, nil, "cat", "config"); codeVon(da) != "kein_repo" {
				return fehl(errors.New("Im Haushalt gibt es schon ein Repository. Bitte das Passwort vom Notfallblatt eingeben."))
			}
			return fehl(err)
		}
	} else if _, err := a.restic(ctx, eigener, nil, "cat", "config"); err != nil {
		if codeVon(err) == "passwort" {
			return fehl(errors.New("Das Passwort stimmt nicht. Es steht auf dem Notfallblatt."))
		}
		return fehl(err)
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1e6))
	if err != nil {
		return err
	}
	return a.aendere(func(z *Zustand) {
		z.RepoBereit, z.Pruefcode = true, fmt.Sprintf("%06d", n)
		if !neu { // Notfallblatt existiert schon, das Passwort wurde davon abgeschrieben
			z.Bestaetigt = true
		}
	})
}

// Bestaetigen schließt die Einrichtung mit dem Code vom Notfallblatt ab.
func (a *Agent) Bestaetigen(code string) error {
	z := a.lies()
	if !z.RepoBereit {
		return errors.New("Bitte zuerst das Repository einrichten")
	}
	if strings.TrimSpace(code) != z.Pruefcode {
		return errors.New("Der Prüfcode stimmt nicht. Er steht unten auf dem ausgedruckten Notfallblatt.")
	}
	return a.aendere(func(z *Zustand) { z.Bestaetigt = true })
}

var (
	zeitRE = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	planRE = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,39}$`)
	gastRE = regexp.MustCompile(`^[1-9][0-9]{2,8}$`)
)

// SetzePlaene ändert die Pläne. Aufrufbar nur lokal auf dem Gerät.
func (a *Agent) SetzePlaene(l []Plan) error {
	namen := map[string]bool{}
	for i := range l {
		p := &l[i]
		if !planRE.MatchString(p.Name) || namen[p.Name] {
			return errors.New("Jeder Plan braucht einen eigenen Namen aus Buchstaben, Ziffern und Leerzeichen")
		}
		namen[p.Name] = true
		if !zeitRE.MatchString(p.Zeit) {
			return fmt.Errorf("Plan „%s“: Bitte eine Uhrzeit wie 20:30 eingeben", p.Name)
		}
		switch p.Art {
		case "dateien":
			if len(p.Pfade) == 0 {
				return fmt.Errorf("Plan „%s“: Bitte mindestens einen Ordner wählen", p.Name)
			}
			for _, x := range p.Pfade {
				if !filepath.IsAbs(x) {
					return fmt.Errorf("Plan „%s“: %q ist kein vollständiger Pfad", p.Name, x)
				}
			}
			p.Pfade = ohneDoppelte(p.Pfade)
		case "proxmox":
			for _, g := range p.Gaeste {
				if !gastRE.MatchString(g) {
					return fmt.Errorf("Plan „%s“: %q ist keine VM-ID", p.Name, g)
				}
			}
		default:
			return fmt.Errorf("Plan „%s“: unbekannte Art", p.Name)
		}
	}
	return a.aendere(func(z *Zustand) { z.Plaene = l })
}

// faellig berechnet den nächsten Termin. Verpasste Termine sind sofort fällig.
func faellig(zeit string, letzte int64, jetzt time.Time) (naechste time.Time) {
	var h, m int
	_, _ = fmt.Sscanf(zeit, "%d:%d", &h, &m)
	t := time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day(), h, m, 0, 0, jetzt.Location())
	if t.After(jetzt) {
		t = t.AddDate(0, 0, -1) // letzter vergangener Termin
	}
	if letzte >= t.Unix() {
		return t.AddDate(0, 0, 1)
	}
	return t
}

// So lange gilt ein Start noch als pünktlich, wenn der Plan nichts nachholt.
// Das deckt den Systemstart und einen Wiederholungsversuch ab.
const kulanz = time.Hour

// termin ist der nächste Start des Plans. Ohne Nachholen verfällt ein verpasster
// Termin, außer eine andere Aufgabe des Agents hat ihn aufgehalten (vorgemerkt).
func (p Plan) termin(letzte, vorgemerkt int64, jetzt time.Time) time.Time {
	t := faellig(p.Zeit, letzte, jetzt)
	if p.NichtNachholen && jetzt.Sub(t) > kulanz && t.Unix() != vorgemerkt {
		return t.AddDate(0, 0, 1)
	}
	return t
}

// vormerken hält Termine fest, die während einer laufenden Aufgabe eintreten.
func (a *Agent) vormerken(z Zustand, jetzt time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range z.Plaene {
		if t := p.termin(z.Letzte[p.Name], a.vorgemerkt[p.Name], jetzt); p.Aktiv && !t.After(jetzt) {
			if a.vorgemerkt == nil {
				a.vorgemerkt = map[string]int64{}
			}
			a.vorgemerkt[p.Name] = t.Unix()
		}
	}
}

func (a *Agent) naechster(p Plan, z Zustand, jetzt time.Time) time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return p.termin(z.Letzte[p.Name], a.vorgemerkt[p.Name], jetzt)
}

// Starten startet Proxy, Zeitplan und Kontakt zum Node.
func (a *Agent) Starten(ctx context.Context) error {
	if err := a.proxyStarten(ctx); err != nil {
		return err
	}
	a.notiz(true, "Dienst gestartet, Version "+a.Version)
	a.nachUpdate(ctx)
	go func() {
		a.melden(ctx)
		t := time.NewTicker(a.Takt)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.melden(ctx)
				a.planen(ctx)
				a.autoUpdate(ctx)
			}
		}
	}()
	return nil
}

func (a *Agent) planen(ctx context.Context) {
	// Die Sperre bleibt von der Prüfung bis zum Ende der Sicherung. Sonst liefe
	// eine Sicherung doppelt, die inzwischen von Hand gestartet wurde.
	if !a.arbeit.TryLock() {
		a.vormerken(a.lies(), time.Now())
		return
	}
	uebergeben := false
	defer func() {
		if !uebergeben {
			a.arbeit.Unlock()
		}
	}()
	z := a.lies()
	if !z.RepoBereit || !z.Bestaetigt {
		return
	}
	jetzt := time.Now()
	for _, p := range z.Plaene {
		if p.Aktiv && !a.naechster(p, z, jetzt).After(jetzt) && jetzt.Unix()-z.Versuch[p.Name] >= int64(versuchAbstand/time.Second) {
			if a.nodeDa(ctx) { // unterwegs: warten, bis das Gerät wieder zu Hause ist
				uebergeben = true
				go func() {
					defer a.arbeit.Unlock()
					a.sichere(ctx, p)
				}()
			} else {
				a.wartetAufNode(p, a.naechster(p, z, jetzt).Unix())
			}
			return
		}
	}
}

// wartetAufNode hält je Termin einmal fest, warum die Sicherung noch nicht läuft.
func (a *Agent) wartetAufNode(p Plan, termin int64) {
	a.mu.Lock()
	schon := a.wartet[p.Name] == termin
	if a.wartet == nil {
		a.wartet = map[string]int64{}
	}
	a.wartet[p.Name] = termin
	a.mu.Unlock()
	if !schon {
		a.notiz(false, "Sicherung „"+p.Name+"“ ist fällig, aber der Node ist nicht erreichbar. Sie startet, sobald er wieder da ist.")
	}
}

func (a *Agent) nodeDa(ctx context.Context) bool {
	ctx, ab := context.WithTimeout(ctx, 8*time.Second)
	defer ab()
	return a.ruf(ctx, http.MethodGet, "/healthz", nil, nil) == nil
}

func (a *Agent) melden(ctx context.Context) {
	z := a.lies()
	if z.Zugang.ID == "" {
		return
	}
	jetzt := time.Now()
	m := protokoll.Meldung{Version: a.Version, Eingerichtet: z.RepoBereit && z.Bestaetigt, Schluessel: base64.StdEncoding.EncodeToString(ed25519.PrivateKey(z.SignKey).Public().(ed25519.PublicKey))}
	for _, p := range z.Plaene {
		if p.Aktiv {
			m.Plaene = append(m.Plaene, protokoll.Plan{Name: p.Name, Zeit: p.Zeit, Letzte: z.Letzte[p.Name], Naechste: a.naechster(p, z, jetzt).Unix()})
		}
	}
	var an protokoll.Antwort
	cctx, ab := context.WithTimeout(ctx, 20*time.Second)
	defer ab()
	err := a.ruf(cctx, http.MethodPost, "/agent/melden", m, &an)
	a.mu.Lock()
	a.nodeFehler = ""
	if err != nil {
		a.nodeFehler = err.Error()
	} else {
		a.kontakt = jetzt.Unix()
	}
	a.mu.Unlock()
	if err != nil {
		return
	}
	adr := slices.DeleteFunc(an.Adressen, func(s string) bool { return net.ParseIP(s) == nil })
	if len(adr) > 0 && !slices.Equal(adr, z.Adressen) || an.Verwaltung != z.Verwaltung || behaltenRE.MatchString(an.Aufbewahrung) && an.Aufbewahrung != z.Behalten {
		_ = a.aendere(func(z *Zustand) {
			if len(adr) > 0 {
				z.Adressen = adr
			}
			z.Verwaltung = an.Verwaltung
			if behaltenRE.MatchString(an.Aufbewahrung) {
				z.Behalten = an.Aufbewahrung
			}
		})
	}
	if an.Verwaltung != z.Verwaltung {
		a.notiz(true, map[bool]string{true: "Dieses Gerät ist jetzt das Verwaltungsgerät", false: "Dieses Gerät ist nicht mehr das Verwaltungsgerät"}[an.Verwaltung])
	}
	a.angebot(an.AgentVersion)
	a.berichteSenden(ctx)
	for _, x := range an.Auftraege {
		a.auftrag(ctx, x.Art)
	}
}

var behaltenRE = regexp.MustCompile(`^([1-9][0-9]{0,3}y)?([1-9][0-9]{0,3}m)?([1-9][0-9]{0,3}d)?([1-9][0-9]{0,3}h)?$`)

// auftrag führt nur fest definierte Aufgaben aus. Der Node kann weder Befehle
// noch Pfade übergeben; auch der Inhalt der Pläne ist hier nicht änderbar.
func (a *Agent) auftrag(ctx context.Context, art string) bool {
	z := a.lies()
	if !z.RepoBereit || !z.Bestaetigt {
		return false
	}
	switch art {
	case protokoll.Sicherung:
		stand := a.erfolgsstand()
		go func() {
			for _, p := range z.Plaene {
				if p.Aktiv {
					a.Sichern(ctx, p, stand[p.Name])
				}
			}
		}()
	case protokoll.Pruefung:
		go a.Pruefen(ctx)
	case protokoll.Wartung:
		go a.Warten(ctx)
	case protokoll.TestRestore:
		go a.TestRestore(ctx)
	default:
		a.notiz(false, "Unbekannter Auftrag vom Node abgelehnt")
		return false
	}
	return true
}

func (a *Agent) berichten(ctx context.Context, b protokoll.Bericht) {
	b.Ende = time.Now().Unix()
	_ = a.aendere(func(z *Zustand) {
		if z.Offen = append(z.Offen, b); len(z.Offen) > 100 {
			z.Offen = z.Offen[len(z.Offen)-100:]
		}
	})
	a.berichteSenden(ctx)
}

func (a *Agent) berichteSenden(ctx context.Context) {
	a.senden.Lock() // sonst ginge derselbe Bericht zweimal hinaus
	defer a.senden.Unlock()
	for {
		z := a.lies()
		if len(z.Offen) == 0 {
			return
		}
		if err := a.ruf(ctx, http.MethodPost, "/agent/bericht", z.Offen[0], nil); err != nil && strings.HasPrefix(err.Error(), "Node nicht erreichbar") {
			return
		}
		erster := z.Offen[0]
		_ = a.aendere(func(z *Zustand) {
			if len(z.Offen) > 0 && z.Offen[0] == erster {
				z.Offen = slices.Clone(z.Offen[1:])
			}
		})
	}
}
