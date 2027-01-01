package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"golang.org/x/term"

	"tandembackup/internal/agent"
)

const hilfe = `Aufruf: tandembackup-agent <Befehl>

Einrichten
  einrichten                         Schritt für Schritt durch alles führen
  koppeln [--ip ADRESSE] [--name NAME] NODE CODE
                                     Gerät anmelden, z. B. backup.example.com:8443 ABCDE-FGHJK
  neu                                neues Repository mit neuem Passwort anlegen
  beitreten                          vorhandenem Repository beitreten, fragt nach dem Passwort
  notfallblatt [DATEI]               Notfallblatt anzeigen oder als HTML-Datei zum Drucken speichern
  bestaetigen CODE                   sichere Ablage des Notfallblatts bestätigen
  adresse NODE                       neue Adresse des Nodes eintragen

Sichern
  zustand [--json]                   Zustand anzeigen
  protokoll                          Sicherungen, Wiederherstellungen und andere Ereignisse anzeigen
  sichern                            alle Pläne jetzt ausführen
  plaene                             Pläne anzeigen
  plan [--ohne MUSTER]… [--nicht-nachholen] NAME HH:MM ORDNER…
                                     Plan für Ordner anlegen oder ersetzen
  plan-vm [--nicht-nachholen] NAME HH:MM [VM-ID…]
                                     Plan für VMs anlegen oder ersetzen (Proxmox, ohne ID: alle)
  plan-aus NAME | plan-an NAME | plan-loeschen NAME
  nachholen an|aus NAME              Sicherung nachholen, wenn das Gerät zur geplanten Zeit aus oder unterwegs war (üblich: an)

Wiederherstellen (--partner liest die Kopie beim Partner)
  staende [--partner]                gesicherte Stände anzeigen
  dateien [--partner] STAND [ORDNER]
                                     Inhalt eines Stands anzeigen
  wiederherstellen [--partner] [--ueberschreiben] --ziel ORDNER STAND [PFAD…]
  vms                                VMs und Container dieses Hosts anzeigen (Proxmox)
  vm-wiederherstellen [--partner] STAND NEUE-ID SPEICHER

Verwaltungsgerät
  pruefen | testen | aufraeumen      Repository prüfen, Kopie beim Partner testen, alte Stände löschen
  freigeben [--ja]                   geprüfte Auffälligkeiten freigeben

Aktualisieren
  update [--pruefen]                 neue Version vom Node installieren, vorher wird die Echtheit geprüft
  update-automatisch an|aus          neue Versionen von selbst installieren

Sonstiges
  api METHODE PFAD [JSON | -]        lokale Schnittstelle für Skripte, - liest JSON von der Eingabe
  status                             kurzer Zustand als JSON (unter Windows ohne Administratorrechte)
  dienst                             als Dienst laufen (startet das System)
  version`

type zustand struct {
	Version, System, Name, Host string
	Gekoppelt, Bestaetigt       bool
	Verwaltung                  bool
	RepoBereit                  bool `json:"repo_bereit"`
	Behalten                    string
	Plaene                      []agent.Plan
	Letzte                      map[string]int64
	Lauf                        agent.Lauf
	Protokoll                   []agent.Protokollzeile
	NodeFehler                  string `json:"node_fehler"`
	Update                      struct {
		Version, Hindernis string
		Automatisch        bool
	}
}

func ruf(methode, pfad string, rein any) ([]byte, error) {
	b, err := json.Marshal(rein)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(methode, "http://agent"+pfad, bytes.NewReader(b)) //nolint:gosec // fester Host, die Verbindung geht immer an den eigenen Dienst
	if err != nil {
		return nil, err
	}
	c := http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: agent.Verbinden(ordner(), agent.Offen(methode, req.URL.Path))}}
	if methode == http.MethodGet && (req.URL.Path == "/api/status" || req.URL.Path == "/api/zustand") {
		c.Timeout = 15 * time.Second // kommt sofort, außer der Dienst startet gerade neu
	}
	r, err := c.Do(req) //nolint:gosec // siehe oben
	if errors.Is(err, os.ErrPermission) {
		return nil, errors.New("Bitte mit Administratorrechten ausführen (Linux: sudo)")
	} else if err != nil {
		return nil, errors.New("Der Agent-Dienst läuft nicht")
	}
	defer r.Body.Close()
	aus, err := io.ReadAll(r.Body)
	if r.StatusCode != http.StatusOK {
		return nil, errors.New(strings.TrimSpace(string(aus)))
	}
	return aus, err
}

func hole[T any](pfad string) (v T, err error) {
	b, err := ruf("GET", pfad, nil)
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	return v, err
}

func sende(methode, pfad string, rein any) error {
	_, err := ruf(methode, pfad, rein)
	return err
}

// sauber entfernt Steuerzeichen: Dateinamen dürfen das Terminal nicht steuern.
func sauber(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, s)
}

func groesse(b int64) string {
	f, e := float64(b), 0
	for f >= 1000 && e < 4 {
		f, e = f/1000, e+1
	}
	if e == 0 {
		return fmt.Sprintf("%d B", b)
	}
	return strings.Replace(fmt.Sprintf("%.1f %s", f, []string{"", "kB", "MB", "GB", "TB"}[e]), ".", ",", 1)
}

func wann(s int64) string {
	if s == 0 {
		return "noch nie"
	}
	return time.Unix(s, 0).Format("02.01.2006 15:04")
}

func tabelle(zeilen [][]string) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	for _, z := range zeilen {
		for i := range z {
			z[i] = sauber(z[i])
		}
		fmt.Fprintln(w, strings.Join(z, "\t"))
	}
	_ = w.Flush()
}

type liste []string

func (l *liste) String() string     { return strings.Join(*l, ", ") }
func (l *liste) Set(s string) error { *l = append(*l, s); return nil }

// lese erlaubt Optionen auch nach den übrigen Angaben. Nach „--“ folgen nur noch Angaben.
func lese(f *flag.FlagSet, arg []string, mindestens, hoechstens int) ([]string, error) {
	f.SetOutput(io.Discard)
	var rest []string
	for {
		if err := f.Parse(arg); err != nil {
			return nil, optionFehler(f.Name(), err)
		}
		n := len(arg) - f.NArg()
		if f.NArg() == 0 || n > 0 && arg[n-1] == "--" {
			rest = append(rest, f.Args()...)
			break
		}
		rest, arg = append(rest, f.Arg(0)), f.Args()[1:]
	}
	if len(rest) < mindestens || hoechstens >= 0 && len(rest) > hoechstens {
		return nil, anzahlFehler(f.Name(), rest)
	}
	return rest, nil
}

func quelleFlag(f *flag.FlagSet) func() string {
	p := f.Bool("partner", false, "")
	return func() string {
		if *p {
			return "b"
		}
		return "r"
	}
}

func zeigeZustand() error {
	z, err := hole[zustand]("/api/zustand")
	if err != nil {
		return err
	}
	fmt.Printf("%s, TandemBackup %s\n", sauber(z.Name), z.Version)
	if !z.Gekoppelt || !z.RepoBereit || !z.Bestaetigt {
		fmt.Println("Die Einrichtung ist noch nicht abgeschlossen: tandembackup-agent einrichten")
		return nil
	}
	aktiv := slices.ContainsFunc(z.Plaene, func(p agent.Plan) bool { return p.Aktiv })
	switch {
	case z.NodeFehler != "":
		fmt.Printf("Node %s ist gerade nicht erreichbar: %s\nVerpasste Sicherungen werden nachgeholt, wenn das beim Plan eingeschaltet ist.\n", z.Host, sauber(z.NodeFehler))
	case !aktiv:
		fmt.Printf("Verbunden mit %s. Es ist noch kein Plan eingeschaltet.\n", z.Host)
	default:
		fmt.Printf("Verbunden mit %s. Sicherungen laufen automatisch.\n", z.Host)
	}
	if z.Update.Version != "" {
		fmt.Printf("Version %s ist verfügbar: tandembackup-agent update\n", sauber(z.Update.Version))
	}
	if z.Lauf.Aktiv {
		fmt.Printf("Läuft gerade: %s, %.0f %%\n", sauber(z.Lauf.Was), z.Lauf.Anteil*100)
	}
	if z.Verwaltung {
		fmt.Printf("Verwaltungsgerät, Stände behalten: %s\n", z.Behalten)
	}
	if n := len(z.Protokoll); n > 0 {
		m := z.Protokoll[n-1]
		fmt.Printf("Letzte Meldung: %s %s\n", wann(m.Zeit), sauber(m.Text))
	}
	if len(z.Plaene) > 0 {
		fmt.Println()
		zeigePlaene(z)
	}
	return nil
}

func zeigePlaene(z zustand) {
	l := [][]string{{"PLAN", "TÄGLICH UM", "NACHHOLEN", "ZULETZT", "INHALT"}}
	for _, p := range z.Plaene {
		zeit, was := p.Zeit, strings.Join(p.Pfade, ", ")
		if !p.Aktiv {
			zeit = "aus"
		}
		if p.Art == "proxmox" {
			if was = "VMs " + strings.Join(p.Gaeste, ", "); len(p.Gaeste) == 0 {
				was = "alle VMs und Container"
			}
		}
		if len(p.Ausschluesse) > 0 {
			was += " (ohne " + strings.Join(p.Ausschluesse, ", ") + ")"
		}
		l = append(l, []string{p.Name, zeit, map[bool]string{true: "nein", false: "ja"}[p.NichtNachholen], wann(z.Letzte[p.Name]), was})
	}
	tabelle(l)
}

// aktualisiere stößt das Update an und wartet, bis der neue Dienst antwortet.
func aktualisiere(nurPruefen bool) error {
	z, err := hole[zustand]("/api/zustand")
	if err != nil {
		return err
	}
	fmt.Printf("Installiert: %s\nAutomatische Updates: %s\n", z.Version, map[bool]string{true: "an", false: "aus"}[z.Update.Automatisch])
	if z.Update.Hindernis != "" {
		return errors.New(z.Update.Hindernis)
	}
	if z.Update.Version == "" {
		fmt.Println("Der Node hält keine neuere Version bereit.")
		return nil
	}
	fmt.Printf("Verfügbar: %s\n", sauber(z.Update.Version))
	if nurPruefen {
		return nil
	}
	if err := sende("POST", "/api/update", nil); err != nil {
		return err
	}
	fmt.Println("Die Echtheit ist geprüft, die Installation läuft …")
	for range 120 {
		time.Sleep(time.Second)
		n, err := hole[zustand]("/api/zustand")
		if err != nil {
			continue // der Dienst startet gerade neu
		}
		if n.Version != z.Version {
			fmt.Printf("Fertig. Installiert: %s\n", sauber(n.Version))
			return nil
		}
		if !n.Lauf.Aktiv {
			break
		}
	}
	return errors.New("Das Update hat nicht geklappt. Einzelheiten: tandembackup-agent protokoll")
}

// aenderePlaene lädt, ändert und speichert. Der Dienst prüft alle Angaben.
func aenderePlaene(f func([]agent.Plan) ([]agent.Plan, error)) error {
	z, err := hole[zustand]("/api/zustand")
	if err != nil {
		return err
	}
	l, err := f(z.Plaene)
	if err != nil {
		return err
	}
	return sende("PUT", "/api/plaene", l)
}

func setzePlan(neu agent.Plan) error {
	return aenderePlaene(func(l []agent.Plan) ([]agent.Plan, error) {
		if i := slices.IndexFunc(l, func(p agent.Plan) bool { return p.Name == neu.Name }); i >= 0 {
			l[i] = neu
			return l, nil
		}
		return append(l, neu), nil
	})
}

func nachholen(name string, an bool) error {
	return aenderePlaene(func(l []agent.Plan) ([]agent.Plan, error) {
		i := slices.IndexFunc(l, func(p agent.Plan) bool { return p.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("Es gibt keinen Plan „%s“", name)
		}
		l[i].NichtNachholen = !an
		return l, nil
	})
}

func einPlan(name, was string) error {
	return aenderePlaene(func(l []agent.Plan) ([]agent.Plan, error) {
		i := slices.IndexFunc(l, func(p agent.Plan) bool { return p.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("Es gibt keinen Plan „%s“", name)
		}
		if was == "plan-loeschen" {
			return slices.Delete(l, i, i+1), nil
		}
		l[i].Aktiv = was == "plan-an"
		return l, nil
	})
}

// mitFortschritt zeigt im Terminal, wie weit der Dienst ist, bis f fertig ist.
func mitFortschritt(f func() error) error {
	if !term.IsTerminal(int(os.Stderr.Fd())) {
		return f()
	}
	ctx, halt := context.WithCancel(context.Background())
	fertig := make(chan struct{})
	go func() {
		defer close(fertig)
		for {
			select {
			case <-ctx.Done():
				fmt.Fprint(os.Stderr, "\r\033[K")
				return
			case <-time.After(time.Second):
				if z, err := hole[zustand]("/api/zustand"); err == nil && z.Lauf.Aktiv {
					fmt.Fprintf(os.Stderr, "\r\033[K%s: %.0f %%", sauber(z.Lauf.Was), z.Lauf.Anteil*100)
				}
			}
		}
	}()
	err := f()
	halt()
	<-fertig
	return err
}

func liesPasswort() (string, error) {
	fmt.Fprint(os.Stderr, "Passwort vom Notfallblatt (mit Bindestrichen): ")
	var b []byte
	var err error
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		b, err = term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
	} else {
		b, err = io.ReadAll(io.LimitReader(os.Stdin, 500))
	}
	if p := strings.TrimSpace(string(b)); err == nil && p != "" {
		return p, nil
	}
	return "", errors.New("kein Passwort eingegeben")
}

func notfallblatt(datei string) error {
	if datei == "" {
		b, err := ruf("GET", "/api/notfallblatt?form=text", nil)
		if err == nil {
			_, err = os.Stdout.Write(b)
		}
		return err
	}
	b, err := ruf("GET", "/api/notfallblatt", nil)
	if err != nil {
		return err
	}
	return os.WriteFile(datei, b, 0o600)
}

func ja(text string) bool {
	fmt.Fprint(os.Stderr, text+" [j/N] ")
	var s string
	_, _ = fmt.Scanln(&s)
	return strings.EqualFold(s, "j") || strings.EqualFold(s, "ja")
}

// einrichten führt durch alle Schritte und setzt nach einem Abbruch dort fort.
func einrichten() error {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("Dieser Befehl braucht ein Terminal. Für Skripte: koppeln, neu, notfallblatt, bestaetigen, plan")
	}
	ein := bufio.NewReader(os.Stdin)
	frage := func(text, vorgabe string) (string, error) {
		if vorgabe != "" {
			text += " [" + vorgabe + "]"
		}
		fmt.Print(text + ": ")
		s, err := ein.ReadString('\n')
		if s = strings.TrimSpace(s); s == "" {
			s = vorgabe
		}
		return s, err
	}
	// bis wiederholt einen Schritt, bis er gelingt. Strg+C oder Strg+D brechen ab.
	bis := func(f func() (eingabe, fehler error)) error {
		for {
			e, err := f()
			if e != nil {
				return errors.New("Abgebrochen. „tandembackup-agent einrichten“ setzt hier fort")
			}
			if err == nil {
				return nil
			}
			fmt.Println("  Fehler:", err)
		}
	}
	z, err := hole[zustand]("/api/zustand")
	if err != nil {
		return err
	}
	if !z.Gekoppelt {
		fmt.Println("1. Koppeln. Erzeuge auf deinem Node unter „Geräte“ einen Kopplungscode.")
		if err := bis(func() (error, error) {
			var e [4]string
			for i, f := range [][2]string{{"Adresse des Nodes, z. B. backup.example.com:8443", z.Host}, {"Kopplungscode", ""}, {"Name dieses Geräts", z.Name}, {"IP-Adresse des Nodes, nur falls der Name nicht gefunden wird", ""}} {
				var err error
				if e[i], err = frage(f[0], f[1]); err != nil {
					return err, nil
				}
			}
			z.Host, z.Name = e[0], e[2]
			return nil, sende("POST", "/api/koppeln", map[string]string{"host": e[0], "code": e[1], "name": e[2], "ip": e[3]})
		}); err != nil {
			return err
		}
	}
	if !z.RepoBereit {
		fmt.Println("\n2. Repository. Das Passwort deiner Sicherungen verlässt dieses Gerät nicht, auch dein Node kennt es nicht.")
		if err := bis(func() (error, error) {
			w, err := frage("(n)eues Repository anlegen oder einem vorhandenen (b)eitreten?", "n")
			if err != nil {
				return err, nil
			}
			switch strings.ToLower(w) {
			case "n":
				return nil, sende("POST", "/api/einrichten", map[string]string{})
			case "b":
				p, err := liesPasswort()
				if err != nil {
					return nil, err
				}
				return nil, sende("POST", "/api/einrichten", map[string]string{"passwort": p})
			}
			return nil, errors.New("Bitte n oder b eingeben")
		}); err != nil {
			return err
		}
	}
	if z, err = hole[zustand]("/api/zustand"); err != nil {
		return err
	}
	if !z.Bestaetigt {
		fmt.Println("\n3. Notfallblatt. Ohne das Passwort darauf sind deine Daten endgültig verloren, niemand kann es zurücksetzen.")
		fmt.Println("   Bewahre es zweimal auf Papier auf, getrennt von deinen Geräten.")
		if err := bis(func() (error, error) {
			d, err := frage("Datei zum Drucken, z. B. /root/notfallblatt.html (leer: hier anzeigen und abschreiben)", "")
			if err != nil {
				return err, nil
			}
			if err := notfallblatt(d); err != nil {
				return nil, err
			}
			if d != "" {
				fmt.Println("   Gespeichert. Übertrage die Datei zum Drucken und lösche sie danach überall.")
			}
			return nil, nil
		}); err != nil {
			return err
		}
		if err := bis(func() (error, error) {
			c, err := frage("Blatt sicher abgelegt? Dann den Prüfcode vom Blatt eingeben", "")
			if err != nil {
				return err, nil
			}
			return nil, sende("POST", "/api/bestaetigen", map[string]string{"code": c})
		}); err != nil {
			return err
		}
	}
	if len(z.Plaene) == 0 {
		fmt.Println("\n4. Sicherungsplan. Den Namen des Plans sieht auch dein Node, die Ordner nicht.")
		if err := bis(func() (error, error) {
			if z.System == "proxmox" {
				w, err := frage("Alle VMs und Container täglich sichern? (j/n)", "j")
				if err != nil {
					return err, nil
				}
				if strings.EqualFold(w, "j") {
					zeit, err := frage("Uhrzeit", "02:00")
					if err != nil {
						return err, nil
					}
					return nil, setzePlan(agent.Plan{Name: "VMs", Art: "proxmox", Zeit: zeit, Aktiv: true})
				}
			}
			p := agent.Plan{Name: "Daten", Art: "dateien", Aktiv: true}
			for {
				o, err := frage("Ordner (leer: fertig)", "")
				if err != nil {
					return err, nil
				}
				if o == "" {
					break
				}
				if i, err := os.Stat(o); err != nil || !i.IsDir() || !filepath.IsAbs(o) {
					fmt.Println("  Diesen Ordner gibt es nicht. Bitte vollständig angeben, z. B. /home")
					continue
				}
				if da := agent.Umfasst(p.Pfade, o); da != "" {
					fmt.Printf("  Schon dabei: %s\n", sauber(da))
					continue
				}
				if z := agent.Linkziel(o); z != "" {
					fmt.Printf("  Das ist ein Link. Gesichert wird auch sein Ziel: %s\n", sauber(z))
				}
				p.Pfade = append(p.Pfade, o)
			}
			var err error
			if p.Zeit, err = frage("Uhrzeit", "20:00"); err != nil {
				return err, nil
			}
			return nil, setzePlan(p)
		}); err != nil {
			return err
		}
	}
	fmt.Println("\nFertig. Sicherungen laufen jetzt automatisch. Prüfen: tandembackup-agent zustand")
	return nil
}

func befehl(arg []string) error {
	f := flag.NewFlagSet(arg[0], flag.ContinueOnError)
	quelle := quelleFlag(f)
	n := func(min, max int) ([]string, error) { return lese(f, arg[1:], min, max) }
	gut := func(err error, text string) error {
		if err == nil {
			fmt.Println(text)
		}
		return err
	}
	if s := schreibweise(arg[0]); s != "" && willHilfe(arg[1:]) {
		fmt.Println("Aufruf: tandembackup-agent " + s)
		return nil
	}
	switch arg[0] {
	case "einrichten":
		return einrichten()
	case "koppeln":
		ip, name := f.String("ip", "", ""), f.String("name", "", "")
		a, err := n(2, 2)
		if err != nil {
			return err
		}
		return gut(sende("POST", "/api/koppeln", map[string]string{"host": a[0], "code": a[1], "ip": *ip, "name": *name}), "Gekoppelt. Weiter mit „neu“ oder „beitreten“.")
	case "adresse":
		a, err := n(1, 1)
		if err != nil {
			return err
		}
		return gut(sende("POST", "/api/node", map[string]string{"host": a[0]}), "Adresse geprüft und gespeichert.")
	case "neu":
		return gut(sende("POST", "/api/einrichten", map[string]string{}), "Repository angelegt. Jetzt das Notfallblatt sichern: tandembackup-agent notfallblatt")
	case "beitreten":
		p, err := liesPasswort()
		if err != nil {
			return err
		}
		return gut(sende("POST", "/api/einrichten", map[string]string{"passwort": p}), "Beigetreten.")
	case "notfallblatt":
		a, err := n(0, 1)
		if err != nil {
			return err
		}
		return notfallblatt(strings.Join(a, ""))
	case "bestaetigen":
		a, err := n(1, 1)
		if err != nil {
			return err
		}
		return gut(sende("POST", "/api/bestaetigen", map[string]string{"code": a[0]}), "Bestätigt. Sicherungen können beginnen.")
	case "zustand":
		roh := f.Bool("json", false, "")
		if _, err := n(0, 0); err != nil {
			return err
		}
		if !*roh {
			return zeigeZustand()
		}
		b, err := ruf("GET", "/api/zustand", nil)
		if err == nil {
			_, err = os.Stdout.Write(b)
		}
		return err
	case "status":
		b, err := ruf("GET", "/api/status", nil)
		if err == nil {
			_, err = os.Stdout.Write(b)
		}
		return err
	case "protokoll":
		l, err := hole[[]agent.Protokollzeile]("/api/protokoll")
		if err != nil {
			return err
		}
		for _, m := range l {
			fmt.Printf("%s  %-6s  %s\n", wann(m.Zeit), map[bool]string{true: "ok", false: "FEHLER"}[m.OK], sauber(m.Text))
		}
		return nil
	case "plaene":
		z, err := hole[zustand]("/api/zustand")
		if err == nil {
			zeigePlaene(z)
		}
		return err
	case "plan":
		var ohne liste
		f.Var(&ohne, "ohne", "")
		nicht := f.Bool("nicht-nachholen", false, "")
		a, err := n(3, -1)
		if err != nil {
			return err
		}
		return gut(setzePlan(agent.Plan{Name: a[0], Art: "dateien", Zeit: a[1], Pfade: a[2:], Ausschluesse: ohne, Aktiv: true, NichtNachholen: *nicht}), "Plan gespeichert.")
	case "plan-vm":
		nicht := f.Bool("nicht-nachholen", false, "")
		a, err := n(2, -1)
		if err != nil {
			return err
		}
		return gut(setzePlan(agent.Plan{Name: a[0], Art: "proxmox", Zeit: a[1], Gaeste: a[2:], Aktiv: true, NichtNachholen: *nicht}), "Plan gespeichert.")
	case "plan-an", "plan-aus", "plan-loeschen":
		a, err := n(1, 1)
		if err != nil {
			return err
		}
		return gut(einPlan(a[0], arg[0]), "Gespeichert. Vorhandene Sicherungen bleiben erhalten.")
	case "nachholen":
		a, err := n(2, 2)
		if err != nil {
			return err
		}
		an, err := anAus(arg[0], a[0])
		if err != nil {
			return err
		}
		return gut(nachholen(a[1], an), "Gespeichert.")
	case "sichern", "pruefen", "testen", "aufraeumen":
		art := map[string]string{"sichern": "sicherung", "pruefen": "pruefung", "testen": "testrestore", "aufraeumen": "wartung"}[arg[0]]
		return gut(sende("POST", "/api/jetzt/"+art, nil), "Gestartet. Fortschritt: tandembackup-agent zustand")
	case "freigeben":
		sicher := f.Bool("ja", false, "")
		if _, err := n(0, 0); err != nil {
			return err
		}
		if !*sicher && !ja("Prüfe zuerst, ob alle Geräte sauber sind. Auffälligkeiten geprüft und harmlos?") {
			return errors.New("Nichts freigegeben")
		}
		return gut(sende("POST", "/api/akzeptieren", nil), "Freigegeben.")
	case "staende":
		if _, err := n(0, 0); err != nil {
			return err
		}
		s, err := hole[[]agent.Snapshot]("/api/snapshots?quelle=" + quelle())
		if err != nil {
			return err
		}
		slices.SortFunc(s, func(a, b agent.Snapshot) int { return b.Time.Compare(a.Time) })
		l := [][]string{{"STAND", "ZEIT", "GERÄT", "GRÖSSE", "INHALT"}}
		for _, x := range s {
			l = append(l, []string{x.ID[:min(8, len(x.ID))], x.Time.Local().Format("02.01.2006 15:04"), x.Host, groesse(x.Summary.Bytes), strings.Join(x.Paths, ", ")})
		}
		tabelle(l)
		return nil
	case "dateien":
		a, err := n(1, 2)
		if err != nil {
			return err
		}
		q := url.Values{"quelle": {quelle()}, "snapshot": {a[0]}, "pfad": {"/"}}
		if len(a) == 2 {
			q.Set("pfad", a[1])
		}
		d, err := hole[[]agent.DateiEintrag]("/api/dateien?" + q.Encode())
		if err != nil {
			return err
		}
		l := [][]string{}
		for _, x := range d {
			if x.Type == "dir" {
				l = append(l, []string{"Ordner", "", x.Path})
			} else {
				l = append(l, []string{groesse(x.Size), x.Mtime.Local().Format("02.01.2006 15:04"), x.Path})
			}
		}
		tabelle(l)
		return nil
	case "wiederherstellen":
		ziel, ue := f.String("ziel", "", ""), f.Bool("ueberschreiben", false, "")
		a, err := n(1, -1)
		if err != nil {
			return err
		}
		if *ziel == "" {
			return errors.New("Bitte mit --ziel einen Ordner angeben, am besten einen leeren")
		}
		z, err := filepath.Abs(*ziel)
		if err != nil {
			return err
		}
		return gut(mitFortschritt(func() error {
			return sende("POST", "/api/wiederherstellen?warten=1", map[string]any{"snapshot": a[0], "quelle": quelle(), "pfade": a[1:], "ziel": z, "ueberschreiben": *ue})
		}), "Wiederhergestellt nach "+z)
	case "vms":
		p, err := hole[struct {
			PVE    bool
			Gaeste []agent.Gast
		}]("/api/pve")
		if err != nil {
			return err
		}
		if !p.PVE {
			return errors.New("Das ist kein Proxmox-Host")
		}
		l := [][]string{{"ID", "TYP", "NAME", "STATUS"}}
		for _, g := range p.Gaeste {
			l = append(l, []string{g.ID, g.Typ, g.Name, g.Status})
		}
		tabelle(l)
		return nil
	case "vm-wiederherstellen":
		a, err := n(3, 3)
		if err != nil {
			return err
		}
		return gut(mitFortschritt(func() error {
			return sende("POST", "/api/pve/wiederherstellen", map[string]string{"snapshot": a[0], "quelle": quelle(), "neue_id": a[1], "storage": a[2]})
		}), "Fertig. Bitte in Proxmox starten und prüfen.")
	case "api":
		if len(arg) < 3 {
			return anzahlFehler(arg[0], arg[1:])
		}
		var rein any
		if len(arg) == 4 && arg[3] == "-" { // Geheimnisse gehören nicht in die Prozessliste
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
			if err != nil {
				return err
			}
			rein = json.RawMessage(b)
		} else if len(arg) > 3 {
			rein = json.RawMessage(strings.Join(arg[3:], " "))
		}
		b, err := ruf(arg[1], arg[2], rein)
		if err == nil && string(bytes.TrimSpace(b)) != `{"ok":true}` {
			_, err = os.Stdout.Write(b)
		}
		return err
	case "update":
		nur := f.Bool("pruefen", false, "")
		if _, err := n(0, 0); err != nil {
			return err
		}
		return aktualisiere(*nur)
	case "update-automatisch":
		a, err := n(1, 1)
		if err != nil {
			return err
		}
		an, err := anAus(arg[0], a[0])
		if err != nil {
			return err
		}
		return gut(sende("PUT", "/api/update", map[string]bool{"automatisch": an}), "Gespeichert.")
	case "version":
		fmt.Println(version)
		return nil
	case "hilfe", "help", "--help", "-h":
		fmt.Println(hilfe)
		return nil
	}
	return systemBefehl(arg)
}
