package knoten

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"tandembackup/internal/adresse"
	"tandembackup/internal/dnsprov"
	"tandembackup/internal/netzapi"
	"tandembackup/internal/zertifikat"
)

// Ergebnis einer echten Funktionsprüfung im Assistenten.
type Ergebnis struct {
	Stufe string `json:"stufe"` // ok, fehler, offen
	Text  string `json:"text"`
}

// eingabePruefen testet nach dem Format die echte Funktion.
func (k *Knoten) eingabePruefen(r *http.Request) (any, error) {
	ctx, ab := context.WithTimeout(r.Context(), 25*time.Second)
	defer ab()
	e := k.E()
	neu := e
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&neu); err != nil {
			return nil, errors.New("Ein Wert hat das falsche Format.")
		}
		e.Uebernehmen(&neu)
	}
	if f := neu.Pruefen(); len(f) > 0 {
		return nil, felder(f)
	}
	ok := func(t string) (any, error) { return Ergebnis{"ok", t}, nil }
	schlecht := func(t string) (any, error) { return Ergebnis{"fehler", t}, nil }
	offen := func(t string) (any, error) { return Ergebnis{"offen", t}, nil }
	switch r.PathValue("was") {
	case "apikey":
		if neu.IonosSecret == "" {
			return offen("Noch kein API-Key eingetragen.")
		}
		z, err := dnsprov.Ionos{Prefix: neu.IonosPrefix, Secret: neu.IonosSecret}.Zonen(ctx)
		if err != nil {
			return schlecht(err.Error())
		}
		if neu.Domain != "" && !slices.Contains(z, neu.Domain) {
			return schlecht("Der API-Key ist gültig, aber die Domain " + neu.Domain + " gehört nicht zu diesem IONOS-Konto. Bitte Schreibweise prüfen.")
		}
		if n := neu.WebHost; n != "" && !slices.ContainsFunc(z, func(x string) bool { return n == x || strings.HasSuffix(n, "."+x) }) {
			return schlecht("Die Adresse der Weboberfläche " + n + " liegt in keiner Domain dieses IONOS-Kontos. Dafür lässt sich kein Zertifikat ausstellen.")
		}
		return ok(fmt.Sprintf("Der API-Key ist gültig. Er gilt für %d Domain(s) dieses Kontos; bewahre ihn entsprechend sorgfältig auf.", len(z)))
	case "dyndns":
		if neu.Hostname == "" || neu.IonosSecret == "" {
			return offen("Bitte zuerst Domain, Adresse und API-Key eintragen.")
		}
		a, warnung, err := adresse.Eigene(k.LanIf, k.Netz().Gegenstelle)
		if err != nil {
			return schlecht(err.Error() + ". Ist IPv6 im Router eingeschaltet? FRITZ!Box: Internet > Zugangsdaten > IPv6.")
		}
		if warnung != "" {
			return schlecht(warnung)
		}
		if err := (dnsprov.Ionos{Prefix: neu.IonosPrefix, Secret: neu.IonosSecret}).SetzeAAAA(ctx, neu.Hostname, a); err != nil {
			return schlecht(err.Error())
		}
		return ok("Der DNS-Eintrag bei IONOS steht auf " + a.String() + ".")
	case "aaaa":
		a, _, err := adresse.Eigene(k.LanIf, k.Netz().Gegenstelle)
		if err != nil {
			return schlecht(err.Error())
		}
		l, err := k.DNS.AAAA(ctx, neu.Hostname)
		switch {
		case err != nil:
			return schlecht("Der Name lässt sich nicht abfragen: " + err.Error())
		case len(l) == 1 && l[0] == a:
			return ok("Der DNS-Eintrag zeigt auf diesen Node (" + a.String() + ").")
		case len(l) == 0:
			return offen("Der DNS-Eintrag ist noch nicht da. Der Node legt ihn selbst an, das dauert wenige Minuten.")
		}
		return offen(fmt.Sprintf("Der DNS-Eintrag zeigt noch auf %v statt auf %s. Bitte in wenigen Minuten erneut prüfen.", l, a))
	case "web":
		if neu.WebHost == "" {
			return offen("Keine eigene Adresse eingetragen. Die Weboberfläche nutzt die Adresse des Nodes.")
		}
		l, err := net.DefaultResolver.LookupNetIP(ctx, "ip", neu.WebHost)
		if err != nil {
			return offen("Dieser Node findet den Namen nicht. Das ist in Ordnung, wenn nur dein interner DNS-Server ihn kennt und deine Geräte diesen nutzen.")
		}
		for _, a := range l {
			if eigeneAdresse(a.Unmap()) {
				return ok(fmt.Sprintf("Der Name zeigt auf diesen Node (%s).", a.Unmap()))
			}
		}
		return offen(fmt.Sprintf("Der Name zeigt auf %s, nicht auf diesen Node. Das ist nur richtig, wenn dort ein Reverse Proxy steht.", l[0].Unmap()))
	case "partner_dns":
		if neu.PeerHost == "" {
			return offen("Noch nicht gekoppelt.")
		}
		l, err := k.DNS.AAAA(ctx, neu.PeerHost)
		if err != nil {
			return schlecht("Der Name des Partners lässt sich nicht abfragen: " + err.Error())
		}
		a, err := adresse.Gegenstelle(l)
		if err != nil {
			return schlecht(err.Error() + ". Bitte deinen Tandempartner, seinen Schritt „IONOS und Domain“ zu prüfen.")
		}
		return ok("Der Node deines Tandempartners ist unter " + a.String() + " eingetragen.")
	case "wgport":
		if neu.WGPort == 0 {
			return offen("Noch kein Port gewählt.")
		}
		n, err := netzapi.Lesen(ctx)
		if err != nil {
			return schlecht("Der Netzwerk-Container antwortet nicht. Bitte „docker compose logs netz“ ansehen.")
		}
		if n.Eingerichtet && neu.WGPort == e.WGPort {
			return ok("WireGuard nutzt diesen Port bereits.")
		}
		if err := portFrei(neu.WGPort); err != nil {
			return schlecht(fmt.Sprintf("Der Port %d ist auf diesem Gerät schon belegt. Bitte einen anderen wählen.", neu.WGPort))
		}
		return ok("Der Port ist auf diesem Gerät frei. Ob er von außen erreichbar ist, zeigt erst die Verbindung mit deinem Tandempartner.")
	case "tunnel":
		n, err := netzapi.Lesen(ctx)
		if err != nil {
			return schlecht("Der Netzwerk-Container antwortet nicht. Bitte „docker compose logs netz“ ansehen.")
		}
		if !n.MitGegenst {
			return offen("Noch nicht gekoppelt.")
		}
		if n.Handshake.IsZero() {
			return offen("Die Gegenstelle antwortet noch nicht. Häufigste Ursache: Portfreigabe im Router fehlt. So geht es bei der FRITZ!Box: Internet > Freigaben > Portfreigaben > Gerät auswählen > Neue Freigabe, Protokoll UDP, Port " + fmt.Sprint(e.WGPort) + ", nur IPv6. Eine Freigabe auf einer der beiden Seiten genügt.")
		}
		if _, err := k.fragePeer(ctx); err != nil {
			return schlecht("Der Tunnel stand schon, aber der Node deines Tandempartners antwortet gerade nicht. Läuft er?")
		}
		return ok("Der Tunnel steht. Letzter Kontakt vor " + time.Since(n.Handshake).Round(time.Second).String() + ".")
	case "speicher":
		i := k.L.Untersuchen()
		switch {
		case i.Problem != "":
			return schlecht(i.Problem)
		case i.SDKarte:
			return schlecht("Der Speicherort liegt auf einer SD-Karte. Sie verschleißt schnell. Bitte eine SSD oder Festplatte anschließen und TB_SPEICHER in der Datei .env anpassen.")
		case i.Frei < 10e9:
			return schlecht(fmt.Sprintf("Es sind nur %d GB frei. Bitte einen größeren Datenträger verwenden.", i.Frei/1e9))
		case i.System:
			return Ergebnis{"offen", fmt.Sprintf("%d GB frei. Achtung: Der Ordner liegt auf dem Systemdatenträger. Falls du eine externe Platte nutzen willst, ist sie nicht eingehängt.", i.Frei/1e9)}, nil
		}
		return ok(fmt.Sprintf("%d GB frei. Der Datenträger ist geeignet.", i.Frei/1e9))
	case "zertifikat":
		b, err := k.Zert.Laden()
		if err != nil {
			if errors.Is(err, zertifikat.ErrName) {
				return offen(err.Error() + ".")
			}
			return offen("Noch kein Zertifikat vorhanden. Das Ausstellen dauert nach dem Eintragen des API-Keys einige Minuten.")
		}
		return ok("Zertifikat gültig bis " + b.NotAfter.Format("02.01.2006") + ", ausgestellt von " + b.Issuer.CommonName + ".")
	case "benachrichtigung":
		if neu.GotifyURL == "" && neu.SMTPServer == "" {
			return offen("Noch kein Empfänger eingetragen.")
		}
		p := &Knoten{e: neu}
		if err := p.benachrichtigung("info", "Das ist eine Testnachricht."); err != nil {
			return schlecht(err.Error())
		}
		return ok("Testnachricht gesendet. Bitte prüfen, ob sie angekommen ist.")
	}
	return nil, errors.New("unbekannte Prüfung")
}

func eigeneAdresse(a netip.Addr) bool {
	l, _ := net.InterfaceAddrs()
	return slices.ContainsFunc(l, func(x net.Addr) bool {
		p, err := netip.ParsePrefix(x.String())
		return err == nil && p.Addr() == a
	})
}

func portFrei(p int) error {
	c, err := net.ListenPacket("udp", fmt.Sprintf(":%d", p))
	if err != nil {
		return err
	}
	return c.Close()
}
