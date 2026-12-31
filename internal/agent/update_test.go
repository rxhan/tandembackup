package agent

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tandembackup/internal/protokoll"
)

// updateAgent verbindet einen Agent mit einem nachgestellten Node. installiert
// erhält den Inhalt jeder Datei, die gestartet worden wäre.
func updateAgent(t *testing.T, version, paket string) (a *Agent, installiert chan string) {
	t.Helper()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download/" + protokoll.NachweisDatei:
			_, _ = w.Write([]byte("nachweis"))
		case "/download/paket":
			_, _ = w.Write([]byte(paket))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	a, err := Neu(t.TempDir(), version)
	if err != nil {
		t.Fatal(err)
	}
	a.client = s.Client()
	a.z.Host, a.z.Zugang.ID = strings.TrimPrefix(s.URL, "https://"), "g"
	installiert = make(chan string, 5)
	h, i, p := pruefeHerkunft, installiere, eigenesPaket
	t.Cleanup(func() { pruefeHerkunft, installiere, eigenesPaket = h, i, p })
	eigenesPaket = func() (string, func(string, string) bool, error) {
		return "paket", func(string, string) bool { return true }, nil
	}
	pruefeHerkunft = func(n, summe []byte, _ func(string, string) bool) (string, error) {
		if echt := sha256.Sum256([]byte("echt")); string(n) != "nachweis" || string(summe) != string(echt[:]) {
			return "", errors.New("gefälscht")
		}
		return "1.1.0", nil
	}
	installiere = func(pfad string) error {
		b, err := os.ReadFile(pfad) //nolint:gosec // Testordner
		installiert <- string(b)
		return errors.Join(err, errors.New("Test"))
	}
	return a, installiert
}

func fertig(t *testing.T, a *Agent) {
	t.Helper()
	for range 100 {
		if a.arbeit.TryLock() {
			a.arbeit.Unlock()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Sperre bleibt bestehen")
}

func TestUpdateErstNachPruefung(t *testing.T) {
	a, l := updateAgent(t, "1.0.0", "echt")
	if err := a.Aktualisieren(context.Background()); err != nil {
		t.Fatal(err)
	}
	if x := <-l; x != "echt" {
		t.Error(x)
	}
	fertig(t, a) // gescheiterte Installation gibt die Sperre wieder frei
	if z := a.lies(); z.UpdateVon != "" || z.UpdateVersuch == 0 {
		t.Error(z.UpdateVon, z.UpdateVersuch)
	}
}

func TestUpdateAbgelehnt(t *testing.T) {
	for n, x := range map[string]struct{ version, paket string }{"gefälscht": {"1.0.0", "falsch"}, "gleiche Version": {"1.1.0", "echt"}, "Rückschritt": {"1.2.0", "echt"}} {
		a, l := updateAgent(t, x.version, x.paket)
		if a.Aktualisieren(context.Background()) == nil {
			t.Error(n, "angenommen")
		}
		fertig(t, a)
		if len(l) != 0 {
			t.Error(n, "gestartet")
		}
		if _, err := os.Stat(filepath.Join(a.Ordner, "update")); !errors.Is(err, os.ErrNotExist) {
			t.Error(n, "Datei liegt noch da")
		}
	}
}

func TestUpdateAutomatikNurWennEingeschaltet(t *testing.T) {
	a, l := updateAgent(t, "1.0.0", "echt")
	a.angebot("1.1.0")
	a.autoUpdate(context.Background())
	if len(l) != 0 || a.lies().UpdateVersuch != 0 {
		t.Fatal("ohne Zustimmung aktualisiert")
	}
	_ = a.aendere(func(z *Zustand) { z.UpdateAuto = true })
	a.arbeit.Lock() // laufende Sicherung geht vor
	a.autoUpdate(context.Background())
	a.arbeit.Unlock()
	if len(l) != 0 || a.lies().UpdateVersuch != 0 {
		t.Fatal("während einer Aufgabe aktualisiert")
	}
	a.autoUpdate(context.Background())
	<-l
	fertig(t, a)
	a.autoUpdate(context.Background())
	if len(l) != 0 {
		t.Error("gescheitertes Update sofort wiederholt")
	}
}

func TestAngebot(t *testing.T) {
	a, _ := updateAgent(t, "1.0.0", "")
	for v, soll := range map[string]string{"1.1.0": "1.1.0", "1.0.0": "", "0.9.0": "", "": "", "9.9.9\x1b[2J": "", "neu": ""} {
		if a.angebot(v); a.kurzstatus().Update != soll {
			t.Errorf("%q: %q", v, a.kurzstatus().Update)
		}
	}
}

func TestNurAdministratorenAktualisieren(t *testing.T) {
	if Offen(http.MethodPost, "/api/update") || Offen(http.MethodPut, "/api/update") {
		t.Error("Update ohne Administratorrechte möglich")
	}
}
