package knoten

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"tandembackup/internal/config"
	"tandembackup/internal/netzapi"
)

// Brief ist der Inhalt von Einladung und Antwort. Beide enthalten Geheimnisse
// und gehören nur in vertrauliche Kanäle. Der Vergleich des Prüfcodes am
// Telefon deckt ausgetauschte Briefe auf.
type Brief struct {
	Art        string `json:"art"` // einladung oder antwort
	Name       string `json:"name"`
	Hostname   string `json:"hostname"`
	Port       int    `json:"port"`
	Schluessel string `json:"schluessel"`
	Tunnel     string `json:"tunnel"`
	PeerTunnel string `json:"peer_tunnel"`
	PSK        string `json:"psk,omitempty"`
	Token      string `json:"token"`
	MAC        []byte `json:"mac,omitempty"`
}

const briefKopf = "TANDEMBACKUP1."

func (b Brief) text() string {
	j, _ := json.Marshal(b)
	return briefKopf + base64.RawURLEncoding.EncodeToString(j)
}

func (b Brief) mac(psk string) []byte {
	b.MAC = nil
	j, _ := json.Marshal(b)
	m := hmac.New(sha256.New, []byte(psk))
	m.Write(j)
	return m.Sum(nil)
}

func liesBrief(s, art string) (b Brief, err error) {
	s = strings.Join(strings.Fields(s), "")
	roh, ok := strings.CutPrefix(s, briefKopf)
	if !ok {
		return b, errors.New("Das ist keine Datei von TandemBackup. Bitte den vollständigen Inhalt einfügen.")
	}
	j, err := base64.RawURLEncoding.DecodeString(roh)
	if err != nil || json.Unmarshal(j, &b) != nil {
		return b, errors.New("Die Datei ist unvollständig oder beschädigt. Bitte erneut senden lassen.")
	}
	if b.Art != art {
		return b, map[string]error{"einladung": errors.New("Das ist eine Antwort, keine Einladung."), "antwort": errors.New("Das ist eine Einladung, keine Antwort.")}[art]
	}
	if config.Hostname(b.Hostname) != nil || config.Schluessel(b.Schluessel) != nil || len(b.Token) != 40 {
		return b, errors.New("Die Datei enthält ungültige Angaben.")
	}
	return b, nil
}

func (k *Knoten) bereitZumKoppeln(ctx context.Context) (config.Einstellungen, string, error) {
	e := k.E()
	if e.Hostname == "" || e.WGPort == 0 || e.Name == "" {
		return e, "", errors.New("Bitte zuerst Name, Domain und WireGuard-Port einrichten.")
	}
	n, err := netzapi.Lesen(ctx)
	return e, n.PublicKey, err
}

// Einladen erzeugt die Einladung für den Partner.
func (k *Knoten) Einladen(ctx context.Context) (string, error) {
	e, pub, err := k.bereitZumKoppeln(ctx)
	if err != nil {
		return "", err
	}
	psk, err := netzapi.NeuerPSK(ctx)
	if err != nil {
		return "", err
	}
	// Zufälliges ULA-Netz nach RFC 4193.
	var a [16]byte
	_, _ = rand.Read(a[1:8])
	a[0], a[15] = 0xfd, 1
	hier := netip.AddrFrom16(a)
	a[15] = 2
	dort := netip.AddrFrom16(a)
	token := zufall()
	b := Brief{Art: "einladung", Name: e.Name, Hostname: e.Hostname, Port: e.WGPort, Schluessel: pub, Tunnel: hier.String(), PeerTunnel: dort.String(), PSK: psk, Token: token}
	if err := k.DB.SetzeWert("einladung", b.text()); err != nil {
		return "", err
	}
	_ = k.DB.SetzeWert("kopplung_code", "")
	f, err := k.Aendern(ctx, func(n *config.Einstellungen) {
		n.Tunnel, n.PeerTunnel, n.PSK, n.GastTokenHash = b.Tunnel, b.PeerTunnel, psk, hash(token)
		n.PeerHost, n.PeerPort, n.PeerKey, n.PeerName, n.GastToken = "", 0, "", "", ""
	})
	return b.text(), errors.Join(err, ausFeldern(f))
}

func ausFeldern(f map[string]string) error {
	var err error
	for n, t := range f {
		err = errors.Join(err, fmt.Errorf("%s: %s", n, t))
	}
	return err
}

// Annehmen verarbeitet eine Einladung und liefert die Antwort.
func (k *Knoten) Annehmen(ctx context.Context, text string) (string, error) {
	e, pub, err := k.bereitZumKoppeln(ctx)
	if err != nil {
		return "", err
	}
	in, err := liesBrief(text, "einladung")
	if err != nil {
		return "", err
	}
	if config.Schluessel(in.PSK) != nil {
		return "", errors.New("Die Datei enthält ungültige Angaben.")
	}
	if in.Schluessel == pub {
		return "", errors.New("Das ist deine eigene Einladung. Sie gehört auf den Node deines Tandempartners.")
	}
	token := zufall()
	b := Brief{Art: "antwort", Name: e.Name, Hostname: e.Hostname, Port: e.WGPort, Schluessel: pub, Tunnel: in.PeerTunnel, PeerTunnel: in.Tunnel, Token: token}
	b.MAC = b.mac(in.PSK)
	f, err := k.Aendern(ctx, func(n *config.Einstellungen) {
		n.Tunnel, n.PeerTunnel, n.PSK = in.PeerTunnel, in.Tunnel, in.PSK
		n.PeerHost, n.PeerPort, n.PeerKey, n.PeerName = in.Hostname, in.Port, in.Schluessel, in.Name
		n.GastToken, n.GastTokenHash = in.Token, hash(token)
	})
	if err = errors.Join(err, ausFeldern(f)); err != nil {
		return "", err
	}
	return b.text(), k.DB.SetzeWert("kopplung_code", kopplungsCode(in, b))
}

// Abschliessen verarbeitet die Antwort beim Einladenden.
func (k *Knoten) Abschliessen(ctx context.Context, text string) error {
	b, err := liesBrief(text, "antwort")
	if err != nil {
		return err
	}
	ein, err := liesBrief(k.DB.Wert("einladung"), "einladung")
	if err != nil {
		return errors.New("Es gibt keine offene Einladung. Bitte neu erzeugen.")
	}
	if !hmac.Equal(b.MAC, b.mac(ein.PSK)) || b.Tunnel != ein.PeerTunnel {
		return errors.New("Die Antwort gehört zu einer anderen Einladung. Bitte beide Schritte wiederholen.")
	}
	f, err := k.Aendern(ctx, func(n *config.Einstellungen) {
		n.PeerHost, n.PeerPort, n.PeerKey, n.PeerName, n.GastToken = b.Hostname, b.Port, b.Schluessel, b.Name, b.Token
	})
	if err = errors.Join(err, ausFeldern(f)); err != nil {
		return err
	}
	_ = k.DB.SetzeWert("einladung", "")
	return k.DB.SetzeWert("kopplung_code", kopplungsCode(ein, b))
}

// kopplungsCode ist auf beiden Seiten gleich, wenn niemand dazwischen saß.
func kopplungsCode(ein, ant Brief) string {
	ant.MAC = nil
	h := sha256.Sum256([]byte(ein.text() + "\n" + ant.text()))
	n := (uint64(h[0])<<32 | uint64(h[1])<<24 | uint64(h[2])<<16 | uint64(h[3])<<8 | uint64(h[4])) % 1e10
	return fmt.Sprintf("%05d-%05d", n/1e5, n%1e5)
}
