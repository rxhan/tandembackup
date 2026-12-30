// agent sichert dieses Gerät. Er baut Verbindungen nur selbst auf.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"tandembackup/internal/agent"
	agentweb "tandembackup/web/agent"
)

// version setzt der Build.
var version = "dev"

func ordner() string {
	if o := os.Getenv("TB_AGENT_ORDNER"); o != "" {
		return o
	}
	return agent.StandardOrdner
}

func dienst(ctx context.Context) error {
	a, err := agent.Neu(ordner(), version)
	if err != nil {
		return err
	}
	if err := a.Starten(ctx); err != nil {
		return err
	}
	return a.Bedienen(ctx, agentweb.Handler())
}

func ruf(methode, pfad string, rein any) ([]byte, error) {
	t, err := liesToken()
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(rein)
	if r, ok := rein.(json.RawMessage); ok {
		b = r
	}
	req, err := http.NewRequest(methode, "http://"+agent.UIAdresse+pfad, bytes.NewReader(b)) //nolint:gosec // feste Adresse auf localhost
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-TB-Token", t)
	r, err := http.DefaultClient.Do(req) //nolint:gosec // feste Adresse auf localhost
	if err != nil {
		return nil, errors.New("Der Agent-Dienst läuft nicht")
	}
	defer r.Body.Close()
	aus, err := io.ReadAll(r.Body)
	if r.StatusCode != http.StatusOK {
		return nil, errors.New(strings.TrimSpace(string(aus)))
	}
	return aus, err
}

func liesToken() (string, error) {
	b, err := os.ReadFile(filepath.Join(ordner(), "agent.json"))
	if errors.Is(err, os.ErrPermission) {
		return "", errors.New("Bitte mit Administratorrechten ausführen (Linux: sudo)")
	} else if err != nil {
		return "", errors.New("Der Agent-Dienst läuft noch nicht")
	}
	var z agent.Zustand
	err = json.Unmarshal(b, &z)
	return z.UIToken, err
}

const hilfe = `Aufruf: tandembackup-agent <Befehl>

  koppeln [--ip ADRESSE] [--name NAME] NODE CODE   Gerät anmelden, z. B. node.example.com:8443 ABCDE-FGHIJ
  neu                      neues Repository mit neuem Passwort anlegen
  beitreten                vorhandenem Repository beitreten, Passwort über die Eingabe
  notfallblatt DATEI       Notfallblatt als HTML-Datei zum Ausdrucken speichern
  bestaetigen CODE         sichere Ablage des Notfallblatts bestätigen
  plan NAME HH:MM PFAD…    einfachen Sicherungsplan anlegen
  sichern                  jetzt sichern
  zustand                  Zustand anzeigen
  oeffnen                  Adresse der lokalen Oberfläche anzeigen
  api METHODE PFAD [JSON]  lokale Schnittstelle
  dienst                   als Dienst laufen (startet das System)
  version`

func befehl(arg []string) error {
	zeige := func(b []byte, err error) error {
		if err == nil && len(bytes.TrimSpace(b)) > 0 && string(bytes.TrimSpace(b)) != `{"ok":true}` {
			_, err = os.Stdout.Write(b)
		}
		return err
	}
	switch arg[0] {
	case "dienst":
		ctx, halt := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		defer halt()
		return dienst(ctx)
	case "koppeln":
		f := flag.NewFlagSet("koppeln", flag.ContinueOnError)
		ip, name := f.String("ip", "", "Adresse des Nodes im Heimnetz"), f.String("name", "", "Name dieses Geräts")
		if err := f.Parse(arg[1:]); err != nil {
			return err
		}
		if f.NArg() != 2 {
			return errors.New(hilfe)
		}
		return zeige(ruf("POST", "/api/koppeln", map[string]string{"host": f.Arg(0), "code": f.Arg(1), "ip": *ip, "name": *name}))
	case "neu":
		if err := zeige(ruf("POST", "/api/einrichten", map[string]string{})); err != nil {
			return err
		}
		fmt.Println("Repository angelegt. Jetzt das Notfallblatt speichern und ausdrucken: tandembackup-agent notfallblatt notfallblatt.html")
		return nil
	case "beitreten":
		fmt.Fprint(os.Stderr, "Passwort vom Notfallblatt: ")
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 500))
		if err != nil || len(bytes.TrimSpace(b)) == 0 {
			return errors.New("kein Passwort eingegeben (nach der Eingabe Strg+D drücken)")
		}
		return zeige(ruf("POST", "/api/einrichten", map[string]string{"passwort": strings.TrimSpace(string(b))}))
	case "notfallblatt":
		if len(arg) != 2 {
			return errors.New(hilfe)
		}
		b, err := ruf("GET", "/api/notfallblatt", nil)
		if err != nil {
			return err
		}
		return os.WriteFile(arg[1], b, 0o600) //nolint:gosec // Ziel wählt der Benutzer selbst
	case "bestaetigen":
		if len(arg) != 2 {
			return errors.New(hilfe)
		}
		return zeige(ruf("POST", "/api/bestaetigen", map[string]string{"code": arg[1]}))
	case "plan":
		if len(arg) < 4 {
			return errors.New(hilfe)
		}
		b, err := ruf("GET", "/api/zustand", nil)
		if err != nil {
			return err
		}
		var z struct{ Plaene []agent.Plan }
		if err := json.Unmarshal(b, &z); err != nil {
			return err
		}
		neu := agent.Plan{Name: arg[1], Art: "dateien", Zeit: arg[2], Pfade: arg[3:], Aktiv: true}
		for i, p := range z.Plaene {
			if p.Name == neu.Name {
				z.Plaene = append(z.Plaene[:i], z.Plaene[i+1:]...)
				break
			}
		}
		return zeige(ruf("PUT", "/api/plaene", append(z.Plaene, neu)))
	case "sichern":
		return zeige(ruf("POST", "/api/jetzt/sicherung", nil))
	case "zustand":
		return zeige(ruf("GET", "/api/zustand", nil))
	case "oeffnen", "oeffnen-erhoeht":
		t, err := liesToken()
		if err != nil {
			if arg[0] == "oeffnen" && mehrRechte() {
				return nil
			}
			zeigeFehler(err)
			return err
		}
		link := "http://" + agent.UIAdresse + "/#" + t
		fmt.Println(link)
		return zeigeBrowser(link)
	case "api":
		if len(arg) < 3 {
			return errors.New(hilfe)
		}
		return zeige(ruf(arg[1], arg[2], json.RawMessage(strings.Join(arg[3:], " "))))
	case "version":
		fmt.Println(version)
		return nil
	}
	return systemBefehl(arg)
}

func main() {
	if len(os.Args) < 2 {
		if err := ohneBefehl(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}
	if err := befehl(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "FEHLER:", err)
		os.Exit(1)
	}
}
