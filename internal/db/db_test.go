package db

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigration(t *testing.T) {
	datei := filepath.Join(t.TempDir(), "node.db")
	d, err := Oeffnen(datei)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := d.Einstellungen()
	e.Name = "haus-a"
	if err := d.Speichern(e); err != nil {
		t.Fatal(err)
	}
	if !d.Ereignis("warnung", "x", "y") || d.Ereignis("warnung", "x", "y") {
		t.Fatal("Meldungen müssen zusammengefasst werden")
	}
	if err := d.Vermerke("warnung", "x", "y"); err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	alt := schritte
	defer func() { schritte = alt }()
	schritte = append(schritte[:len(schritte):len(schritte)], "ALTER TABLE repos ADD COLUMN neu TEXT")
	if d, err = Oeffnen(datei); err != nil {
		t.Fatal(err)
	}
	if e, _ = d.Einstellungen(); e.Name != "haus-a" {
		t.Fatal("Daten nach Migration verloren")
	}
	_ = d.Close()
	if l, _ := filepath.Glob(datei + ".vor-*"); len(l) != 1 {
		t.Fatal("Sicherung vor Migration fehlt")
	}
	schritte = alt
	if _, err = Oeffnen(datei); err == nil {
		t.Fatal("neuere Datenbank muss abgelehnt werden")
	}
	_ = os.Remove(datei)
}
