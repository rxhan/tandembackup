package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	alternativeRE = regexp.MustCompile(` \| ([a-z])`)
	optionalRE    = regexp.MustCompile(`\[[^\]]*\]…?|--[a-z-]+ [A-Z]+`)
)

// schreibweise sucht einen Befehl in der Hilfe, z. B. „adresse NODE“. Leer: Den Befehl gibt es nicht.
func schreibweise(befehl string) string {
	for z := range strings.Lines(hilfe) {
		z, ok := strings.CutPrefix(strings.TrimRight(z, "\n"), "  ")
		if !ok || strings.HasPrefix(z, " ") {
			continue
		}
		z, _, _ = strings.Cut(z, "  ") // danach folgt die Beschreibung
		for s := range strings.SplitSeq(alternativeRE.ReplaceAllString(z, "\n$1"), "\n") {
			if name, _, _ := strings.Cut(s, " "); name == befehl {
				return s
			}
		}
	}
	return ""
}

// pflicht nennt die Angaben, die ein Befehl mindestens braucht.
func pflicht(befehl string) []string {
	w := strings.Fields(optionalRE.ReplaceAllString(schreibweise(befehl), ""))
	for i := range w {
		w[i] = strings.TrimSuffix(w[i], "…")
	}
	return w[min(1, len(w)):]
}

func aufrufFehler(befehl, grund string) error {
	return fmt.Errorf("%s\nAufruf: tandembackup-agent %s", grund, schreibweise(befehl))
}

func anzahlFehler(befehl string, rest []string) error {
	if p := pflicht(befehl); len(rest) < len(p) {
		return aufrufFehler(befehl, "Es fehlt: "+strings.Join(p[len(rest):], ", "))
	}
	return aufrufFehler(befehl, "Zu viele Angaben. Text mit Leerzeichen gehört in Anführungszeichen.")
}

func unbekannt(befehl string) error {
	return fmt.Errorf("Den Befehl „%s“ gibt es nicht. Alle Befehle: tandembackup-agent hilfe", sauber(befehl))
}

func optionFehler(befehl string, err error) error {
	t := err.Error()
	if _, o, ok := strings.Cut(t, "provided but not defined: "); ok {
		return aufrufFehler(befehl, "Unbekannte Option: "+sauber(o))
	}
	if _, o, ok := strings.Cut(t, "flag needs an argument: "); ok {
		return aufrufFehler(befehl, "Nach dieser Option fehlt der Wert: "+sauber(o))
	}
	return aufrufFehler(befehl, sauber(t))
}

// willHilfe erkennt „befehl --help“, damit etwa „sichern --help“ nichts startet.
func willHilfe(arg []string) bool {
	if i := slices.Index(arg, "--"); i >= 0 {
		arg = arg[:i]
	}
	return slices.Contains(arg, "--help") || slices.Contains(arg, "-h")
}

func anAus(befehl, wert string) (bool, error) {
	if wert != "an" && wert != "aus" {
		return false, aufrufFehler(befehl, "Bitte „an“ oder „aus“ angeben.")
	}
	return wert == "an", nil
}
