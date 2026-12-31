// Package diagnose prüft die Verbindung und erklärt Fehler in Klartext.
package diagnose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"time"

	"tandembackup/internal/adresse"
	"tandembackup/internal/aufloesen"
	"tandembackup/internal/config"
	"tandembackup/internal/lager"
	"tandembackup/internal/netzapi"
	"tandembackup/internal/zeit"
	"tandembackup/internal/zertifikat"
)

// Stufe ist das Ergebnis einer Prüfung.
type Stufe string

// Ergebnisse, bewusst als Text statt nur als Farbe.
const (
	OK      Stufe = "OK"
	Warnung Stufe = "WARNUNG"
	Fehler  Stufe = "FEHLER"
	Offen   Stufe = "NOCH NICHT PRÜFBAR"
)

// Befund ist eine Zeile der Diagnose.
type Befund struct {
	Name  string
	Stufe Stufe
	Text  string
}

// ProbeGroesse ist deutlich größer als ein Paket und deckt MTU-Probleme auf.
const ProbeGroesse = 32 << 10

func hole(ctx context.Context, c config.Einstellungen, pfad string) ([]byte, error) {
	ctx, abbrechen := context.WithTimeout(ctx, 5*time.Second)
	defer abbrechen()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://[%s]:%d%s", c.PeerTunnel, netzapi.StatusPort, pfad), nil)
	if err != nil {
		return nil, err
	}
	r, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	return io.ReadAll(io.LimitReader(r.Body, 1<<20))
}

// Tunnel bewertet Handshake und Status-API.
func Tunnel(jetzt time.Time, n netzapi.Status, statusErr error) Befund {
	b := Befund{Name: "Tunnel zum Partner"}
	switch {
	case !n.MitGegenst:
		b.Stufe, b.Text = Offen, "Noch nicht gekoppelt. Das geht in der Weboberfläche unter „Partner“."
	case n.Handshake.IsZero():
		b.Stufe, b.Text = Offen, "Die Gegenstelle hat noch nie geantwortet. Häufigste Ursachen: Der andere Node läuft noch nicht, oder die Portfreigabe im Router fehlt. FRITZ!Box: Internet > Freigaben > Portfreigaben, Gerät wählen, neue Freigabe für UDP und IPv6 mit dem Port aus den Einstellungen."
	case jetzt.Sub(n.Handshake) > 3*time.Minute:
		b.Stufe, b.Text = Fehler, fmt.Sprintf("Kein Kontakt seit %s. Läuft der Node des Partners, und stimmt sein DNS-Eintrag?", jetzt.Sub(n.Handshake).Round(time.Second))
	case statusErr != nil:
		b.Stufe, b.Text = Fehler, "Der Tunnel steht, aber der Node des Partners antwortet nicht. Läuft dort der Container „node“?"
	default:
		b.Stufe, b.Text = OK, fmt.Sprintf("Letzter Kontakt vor %s.", jetzt.Sub(n.Handshake).Round(time.Second))
	}
	return b
}

// Lauf führt alle Prüfungen aus. Er ändert nichts.
func Lauf(ctx context.Context, c config.Einstellungen, speicher lager.Lager, z *zertifikat.Verwalter) []Befund {
	var out []Befund
	add := func(name string, s Stufe, t string) { out = append(out, Befund{name, s, t}) }

	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		add("System", OK, runtime.GOARCH+", 64 Bit")
	}
	switch ok, err := zeit.Abgeglichen(); {
	case err != nil:
		add("Uhrzeit", Offen, "Der Host verrät nicht, ob die Uhr abgeglichen ist. Bitte auf dem Host mit „timedatectl“ prüfen.")
	case ok:
		add("Uhrzeit", OK, "abgeglichen")
	default:
		add("Uhrzeit", Warnung, "Die Uhr ist nicht abgeglichen. Auf dem Host mit „timedatectl set-ntp true“ einschalten.")
	}

	n, err := netzapi.Lesen(ctx)
	if err != nil {
		add("Netzwerk-Container", Fehler, "Antwortet nicht. Nächster Schritt: „docker compose logs netz“ ansehen.")
		return out
	}
	if n.FirewallOk {
		add("Sperre", OK, fmt.Sprintf("aktiv, %d fremde Pakete am WireGuard-Port verworfen", n.Verworfen["fremd_wg"]))
	} else {
		add("Sperre", Fehler, n.FirewallText)
	}

	eigene, warnung, err := adresse.Eigene(n.LanIf, n.Gegenstelle)
	switch {
	case err != nil:
		add("Eigene IPv6-Adresse", Fehler, err.Error()+". Ist IPv6 im Router eingeschaltet?")
	case warnung != "":
		add("Eigene IPv6-Adresse", Fehler, warnung)
	default:
		add("Eigene IPv6-Adresse", OK, eigene.String())
	}

	if i := speicher.Untersuchen(); i.Problem != "" {
		add("Datenträger", Fehler, i.Problem)
	} else if !i.Eingerichtet {
		add("Datenträger", Warnung, "Noch nicht eingerichtet oder nicht eingehängt.")
	} else if i.Voll() {
		add("Datenträger", Fehler, "Voll: nur noch "+i.Nutzbar()+" GB nutzbar (1 GB bleibt als Reserve). Neue Sicherungen scheitern. Bitte einen größeren Datenträger verwenden.")
	} else if i.Frei < lager.Knapp {
		add("Datenträger", Warnung, "Wird knapp: nur noch "+i.Nutzbar()+" GB nutzbar.")
	} else {
		add("Datenträger", OK, i.Nutzbar()+" GB nutzbar")
	}
	if c.Hostname == "" {
		add("Einrichtung", Offen, "Der Assistent in der Weboberfläche ist noch nicht durchlaufen.")
		return out
	}

	r := aufloesen.Neu()
	l, err := r.AAAA(ctx, c.Hostname)
	switch {
	case err != nil:
		add("Eigener DNS-Eintrag", Fehler, err.Error())
	case len(l) == 1 && l[0] == eigene:
		add("Eigener DNS-Eintrag", OK, "zeigt auf diesen Node")
	case c.IonosSecret == "":
		add("Eigener DNS-Eintrag", Fehler, "stimmt nicht mit der eigenen Adresse überein, und der API-Key von IONOS fehlt.")
	default:
		add("Eigener DNS-Eintrag", Warnung, "stimmt noch nicht. Der Node aktualisiert ihn selbst, das dauert wenige Minuten.")
	}

	if c.PeerHost == "" {
		add("DNS-Eintrag des Partners", Offen, "Noch nicht gekoppelt.")
	} else if l, err := r.AAAA(ctx, c.PeerHost); err != nil {
		add("DNS-Eintrag des Partners", Warnung, "Nicht abrufbar, die letzte bekannte Adresse gilt weiter: "+err.Error())
	} else if a, err := adresse.Gegenstelle(l); err != nil {
		add("DNS-Eintrag des Partners", Fehler, err.Error()+". Die letzte bekannte Adresse gilt weiter.")
	} else if a != n.Gegenstelle {
		add("DNS-Eintrag des Partners", Warnung, "neu, wird innerhalb einer Minute übernommen")
	} else {
		add("DNS-Eintrag des Partners", OK, a.String())
	}

	statusErr := errors.New("nicht gekoppelt")
	var s struct{ Version string }
	if n.MitGegenst {
		var b []byte
		if b, statusErr = hole(ctx, c, "/v1/status"); statusErr == nil {
			statusErr = json.Unmarshal(b, &s)
		}
	}
	t := Tunnel(time.Now(), n, statusErr)
	out = append(out, t)
	if t.Stufe == OK {
		add("Node des Partners", OK, "Version "+s.Version)
		if b, err := hole(ctx, c, "/v1/probe"); err != nil || len(b) != ProbeGroesse {
			add("Paketgröße (MTU)", Fehler, fmt.Sprintf("Große Pakete kommen nicht an. Setze die MTU auf beiden Seiten kleiner, z. B. 1280 (aktuell %d).", n.MTU))
		} else {
			add("Paketgröße (MTU)", OK, strconv.Itoa(n.MTU))
		}
	}
	add("Portfreigabe", Offen, "Ob der UDP-Port von außen erreichbar ist, zeigt nur ein Verbindungsaufbau durch den Partner. Es genügt, wenn einer von beiden erreichbar ist.")

	if blatt, err := z.Laden(); errors.Is(err, zertifikat.ErrName) {
		add("Zertifikat", Warnung, err.Error()+".")
	} else if err != nil {
		add("Zertifikat", Warnung, "Noch keines vorhanden. Bis dahin warnt der Browser. Nach einem Fehlversuch steht die Ursache in "+z.Ordner+"/acme-ausgabe.txt.")
	} else if Ueberfaellig(blatt.NotBefore, blatt.NotAfter, time.Now()) {
		add("Zertifikat", Fehler, "läuft am "+blatt.NotAfter.Format("02.01.2006")+" ab, die Erneuerung scheitert offenbar. Ursache: "+z.Ordner+"/acme-ausgabe.txt")
	} else {
		add("Zertifikat", OK, "gültig bis "+blatt.NotAfter.Format("02.01.2006"))
	}
	return out
}

// Ueberfaellig meldet, dass ein Zertifikat längst erneuert sein müsste. Fällig
// ist es nach 2/3 der Laufzeit; nach 5/6 stimmt etwas nicht.
func Ueberfaellig(von, bis, jetzt time.Time) bool {
	return jetzt.After(von.Add(bis.Sub(von) * 5 / 6))
}
