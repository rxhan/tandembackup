package protokoll

import "testing"

func TestKennzahlen(t *testing.T) {
	for soll, b := range map[string]Bericht{
		"14,0 GB gelesen, 7,0 MB neu gespeichert, Dauer 51 s": {Art: Sicherung, Gelesen: 14_004_000_000, Gepackt: 7_000_000, Start: 100, Ende: 151},
		"999 B gelesen, 0 B neu gespeichert, Dauer 2 min 5 s": {Art: Sicherung, Gelesen: 999, Ende: 125},
		"1,0 MB gelesen, Dauer 1 h 1 min":                     {Art: Wiederherstellung, Gelesen: 999_960, Ende: 3661},
		"Dauer 0 s":                                           {Art: Pruefung, Start: 5},
	} {
		if ist := b.Kennzahlen(); ist != soll {
			t.Errorf("%q statt %q", ist, soll)
		}
	}
}

// Ein Node darf keine Wiederherstellung auslösen, der Agent aber darüber berichten.
func TestWiederherstellungNurAlsBericht(t *testing.T) {
	if GueltigeArt(Wiederherstellung) || !GueltigerBericht(Wiederherstellung) || GueltigerBericht("x") {
		t.Error("falsch")
	}
}
