// Package protokoll ist die Sprache zwischen Agent und Node.
package protokoll

import (
	"fmt"
	"strings"

	"tandembackup/internal/manifest"
)

// Aufträge, die ein Node erteilen darf. Mehr versteht der Agent nicht: keine
// Befehle, keine Skripte, keine Pfade.
const (
	Sicherung   = "sicherung"
	Pruefung    = "pruefung"
	Wartung     = "wartung"
	TestRestore = "testrestore"
)

// Wiederherstellung meldet der Agent nur. Ein Node darf sie nie beauftragen.
const Wiederherstellung = "wiederherstellung"

// GueltigeArt prüft gegen die feste Liste.
func GueltigeArt(s string) bool {
	return s == Sicherung || s == Pruefung || s == Wartung || s == TestRestore
}

// GueltigerBericht prüft, worüber ein Agent berichten darf.
func GueltigerBericht(s string) bool { return s == Wiederherstellung || GueltigeArt(s) }

// Kopplung ist die Anmeldung eines Geräts.
type Kopplung struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	System string `json:"system"`
}

// Zugang sind die Zugangsdaten eines Geräts.
type Zugang struct {
	ID        string `json:"id"`
	Token     string `json:"token"`
	Repo      string `json:"repo"`
	Gemeinsam bool   `json:"gemeinsam"`
}

// Plan ist die Außensicht eines Sicherungsplans, ohne Pfade.
type Plan struct {
	Name     string `json:"name"`
	Zeit     string `json:"zeit"`
	Letzte   int64  `json:"letzte"`
	Naechste int64  `json:"naechste"`
}

// Meldung sendet der Agent regelmäßig.
type Meldung struct {
	Version      string `json:"version"`
	Eingerichtet bool   `json:"eingerichtet"`
	Schluessel   string `json:"schluessel"`
	Plaene       []Plan `json:"plaene"`
}

// Auftrag ist ein Eintrag aus der festen Liste.
type Auftrag struct {
	ID  int64  `json:"id"`
	Art string `json:"art"`
}

// NachweisDatei liegt beim Node neben den Agent-Paketen und belegt deren Herkunft.
const NachweisDatei = "tandembackup-agent.sigstore.json"

// Antwort auf eine Meldung.
type Antwort struct {
	Verwaltung   bool      `json:"verwaltung"`
	Aufbewahrung string    `json:"aufbewahrung"`
	Hostname     string    `json:"hostname"`
	Adressen     []string  `json:"adressen"` // im Heimnetz, damit es ohne DNS geht
	Auftraege    []Auftrag `json:"auftraege"`
	// AgentVersion ist die Version der Pakete, die der Node bereithält. Nur ein
	// Hinweis: Der Agent prüft das Paket selbst und entscheidet allein.
	AgentVersion string `json:"agent_version,omitempty"`
}

// Bericht ist das Ergebnis eines Laufs. Code stammt aus einer festen Liste.
type Bericht struct {
	Art     string `json:"art"`
	Plan    string `json:"plan"`
	OK      bool   `json:"ok"`
	Code    string `json:"code"`
	Start   int64  `json:"start"`
	Ende    int64  `json:"ende"`
	Gelesen int64  `json:"gelesen"`
	Neu     int64  `json:"neu"`
	Gepackt int64  `json:"gepackt"`
	Partner bool   `json:"partner,omitempty"` // Wiederherstellung aus der Kopie beim Partner
}

// Kennzahlen fasst Menge und Dauer für das Protokoll zusammen.
func (b Bericht) Kennzahlen() string {
	d := Dauer(b.Ende - b.Start)
	switch {
	case b.Art == Sicherung:
		return fmt.Sprintf("%s gelesen, %s neu gespeichert, Dauer %s", Groesse(b.Gelesen), Groesse(b.Gepackt), d)
	case b.Gelesen > 0:
		return fmt.Sprintf("%s gelesen, Dauer %s", Groesse(b.Gelesen), d)
	}
	return fmt.Sprintf("Dauer %s", d)
}

// Groesse schreibt Bytes lesbar, z. B. „4,1 GB“.
func Groesse(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", max(0, n))
	}
	f, e := float64(n), 0
	for ; f >= 999.95 && e < 4; e++ {
		f /= 1000
	}
	return strings.Replace(fmt.Sprintf("%.1f %s", f, [...]string{"B", "kB", "MB", "GB", "TB"}[e]), ".", ",", 1)
}

// Dauer schreibt Sekunden lesbar, z. B. „2 min 5 s“.
func Dauer(s int64) string {
	s = max(0, s)
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s < 3600:
		return fmt.Sprintf("%d min %d s", s/60, s%60)
	}
	return fmt.Sprintf("%d h %d min", s/3600, s%3600/60)
}

// Bereit meldet, ob der Node Sicherungen annehmen kann. Leerer Code = ja.
type Bereit struct {
	Code string `json:"code"`
}

// Fenster ist der Zugang zum Wartungsfenster.
type Fenster struct {
	Token string `json:"token"`
}

// WartungEnde schließt das Fenster.
type WartungEnde struct {
	Liste *manifest.Signiert `json:"liste"`
}

var klartext = map[string]string{
	"unvollstaendig":    "Einige Dateien konnten nicht gelesen werden. Details zeigt der Agent auf dem Gerät.",
	"passwort":          "Das Repository-Passwort passt nicht.",
	"gesperrt":          "Das Repository ist gesperrt, es läuft vermutlich noch eine andere Aufgabe.",
	"kein_repo":         "Das Repository wurde nicht gefunden.",
	"verbindung":        "Der Node war nicht erreichbar.",
	"beschaedigt":       "Das Repository enthält Fehler. Bitte die Kopie beim Partner nicht löschen und die Prüfung wiederholen.",
	"auffaellige_zeit":  "Snapshots mit auffälligem Datum gefunden. Zur Sicherheit wurde nichts gelöscht. Möglicherweise ist ein Gerät kompromittiert oder seine Uhr geht falsch.",
	"viele_loeschungen": "Es würden ungewöhnlich viele Snapshots gelöscht. Zur Sicherheit wurde nichts gelöscht.",
	"snapshots_fehlen":  "Bekannte Snapshots fehlen auf dem Node. Zur Sicherheit wurde nichts gelöscht.",
	"platte_fehlt":      "Am Node ist der Backup-Datenträger nicht eingehängt.",
	"platte_voll":       "Der Backup-Datenträger am Node ist voll. Vorhandene Sicherungen bleiben erhalten.",
	"beschaeftigt":      "Es lief gerade eine andere Aufgabe, der Versuch wird wiederholt.",
	"abweichung":        "Wiederhergestellte Dateien weichen vom Original ab.",
	"partner_fehlt":     "Die Kopie beim Partner war nicht erreichbar.",
	"pfad_fehlt":        "Kein Pfad des Sicherungsplans ist vorhanden.",
	"vm":                "Mindestens eine VM oder ein Container konnte nicht gesichert werden.",
	"schattenkopie":     "Die Schattenkopie (VSS) konnte nicht erstellt werden.",
}

// Klartext erklärt einen Fehlercode.
func Klartext(code string) string {
	if t := klartext[code]; t != "" {
		return t
	}
	return "Unbekannter Fehler. Details zeigt der Agent auf dem Gerät."
}
