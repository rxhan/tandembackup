package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestAufrufFehler(t *testing.T) {
	for _, f := range []struct{ eingabe, grund, aufruf string }{
		{"vm-wiederherstellen --partner 6c0baa57 110", "Es fehlt: SPEICHER", "vm-wiederherstellen [--partner] STAND NEUE-ID SPEICHER"},
		{"vm-wiederherstellen", "Es fehlt: STAND, NEUE-ID, SPEICHER", "vm-wiederherstellen [--partner] STAND NEUE-ID SPEICHER"},
		{"vm-wiederherstellen a 110 b c", "Zu viele Angaben", "vm-wiederherstellen "},
		{"koppeln backup.example.com", "Es fehlt: CODE", "koppeln "},
		{"plan Dokumente 20:00", "Es fehlt: ORDNER", "plan [--ohne MUSTER]…"},
		{"plan-vm VMs", "Es fehlt: HH:MM", "plan-vm "},
		{"plan-an", "Es fehlt: NAME", "plan-an NAME"},
		{"plan-loeschen", "Es fehlt: NAME", "plan-loeschen NAME"},
		{"wiederherstellen --ziel /tmp/x", "Es fehlt: STAND", "wiederherstellen "},
		{"dateien", "Es fehlt: STAND", "dateien [--partner] STAND [ORDNER]"},
		{"nachholen vielleicht VMs", "„an“ oder „aus“", "nachholen an|aus NAME"},
		{"update-automatisch", "Es fehlt: an|aus", "update-automatisch an|aus"},
		{"staende --patner", "Unbekannte Option: -patner", "staende [--partner]"},
		{"wiederherstellen a --ziel", "fehlt der Wert: -ziel", "wiederherstellen "},
		{"api GET", "Es fehlt: PFAD", "api METHODE PFAD [JSON | -]"},
	} {
		err := befehl(strings.Fields(f.eingabe))
		if err == nil {
			t.Errorf("%s: kein Fehler", f.eingabe)
			continue
		}
		s := err.Error()
		if !strings.Contains(s, f.grund) || !strings.Contains(s, "\nAufruf: tandembackup-agent "+f.aufruf) || strings.Count(s, "\n") != 1 {
			t.Errorf("%s: %s", f.eingabe, s)
		}
	}
	if err := befehl([]string{"gibtsnicht"}); err == nil || !strings.Contains(err.Error(), "„gibtsnicht“ gibt es nicht") {
		t.Error(err)
	}
	if err := befehl([]string{"sichern", "--help"}); err != nil { // startet nichts, sonst gäbe es ohne Dienst einen Fehler
		t.Error(err)
	}
}

// Jeder Befehl muss in der Hilfe stehen, sonst bleibt die Meldung ohne Schreibweise.
func TestBefehleInHilfe(t *testing.T) {
	q, err := os.ReadFile("cli.go")
	if err != nil {
		t.Fatal(err)
	}
	_, rumpf, _ := strings.Cut(string(q), "switch arg[0] {")
	n := 0
	for _, z := range regexp.MustCompile(`(?m)^\tcase (.*):$`).FindAllStringSubmatch(rumpf, -1) {
		for _, b := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(z[1], -1) {
			if n++; !strings.Contains("hilfe help --help -h", b[1]) && schreibweise(b[1]) == "" {
				t.Errorf("%s fehlt in der Hilfe", b[1])
			}
		}
	}
	if n < 30 {
		t.Errorf("nur %d Befehle gefunden", n)
	}
}
