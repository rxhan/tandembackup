package agent

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"tandembackup/internal/herkunft"
	"tandembackup/internal/protokoll"
)

// Der Agent holt neue Versionen vom eigenen Node, vertraut ihm dabei aber nicht:
// Installiert wird nur, was nachweislich aus einem Release dieses Projekts stammt
// und neuer ist als die laufende Version. Auslösen kann ein Update nur das Gerät
// selbst, von Hand oder durch die dort eingeschaltete Automatik.

const (
	maxPaket       = 300 << 20
	updateAbstand  = 6 * time.Hour // nach einem gescheiterten automatischen Versuch
	nachweisDatei  = protokoll.NachweisDatei
	updateLaufText = "Update des Agents"
)

// Für Tests austauschbar.
var (
	pruefeHerkunft = herkunft.Pruefen
	installiere    = installierePaket
	eigenesPaket   = paketFuerSystem
)

func (a *Agent) updateOrdner() string { return a.datei("update") }

// angebot merkt sich die Version, die der Node bereithält. Das ist nur ein
// Hinweis, geprüft wird das Paket selbst.
func (a *Agent) angebot(version string) {
	if !herkunft.Gueltig(version) || !herkunft.Neuer(version, a.Version) {
		version = ""
	}
	a.mu.Lock()
	a.neueVersion = version
	a.mu.Unlock()
}

// lade holt eine Datei aus dem Download-Bereich des Nodes und liefert ihre SHA-256-Summe.
func (a *Agent) lade(ctx context.Context, name, ziel string, grenze int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+a.lies().Host+"/download/"+name, nil)
	if err != nil {
		return nil, err
	}
	r, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Node nicht erreichbar: %w", err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, errors.New("Der Node hält kein Update mit Herkunftsnachweis bereit")
	}
	f, err := os.OpenFile(ziel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // fester Name im geschützten Ordner
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, grenze+1))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return nil, err
	}
	if n > grenze {
		return nil, errors.New("Das Paket ist zu groß")
	}
	return h.Sum(nil), nil
}

// holeUpdate lädt das Paket und prüft es. Erst danach darf es gestartet werden.
func (a *Agent) holeUpdate(ctx context.Context) (pfad, version string, err error) {
	name, passt, err := eigenesPaket()
	if err != nil {
		return "", "", err
	}
	// Nur Administratoren kommen in diesen Ordner, niemand kann die Datei nach der Prüfung tauschen.
	o := a.updateOrdner()
	if err := os.RemoveAll(o); err != nil {
		return "", "", err
	}
	if err := os.Mkdir(o, 0o700); err != nil {
		return "", "", err
	}
	ctx, halt := context.WithTimeout(ctx, 15*time.Minute)
	defer halt()
	nachweis := filepath.Join(o, nachweisDatei)
	if _, err := a.lade(ctx, nachweisDatei, nachweis, 1<<20); err != nil {
		return "", "", err
	}
	b, err := os.ReadFile(nachweis) //nolint:gosec // siehe oben
	if err != nil {
		return "", "", err
	}
	pfad = filepath.Join(o, name)
	summe, err := a.lade(ctx, name, pfad, maxPaket)
	if err != nil {
		return "", "", err
	}
	if version, err = pruefeHerkunft(b, summe, passt); err != nil {
		return "", "", err
	}
	if !herkunft.Neuer(version, a.Version) {
		return "", "", fmt.Errorf("Das Paket ist echt, aber nicht neuer: %s", version)
	}
	return pfad, version, nil
}

// Aktualisieren prüft das Paket vom Node und startet danach die Installation.
// Sie beendet diesen Dienst und startet ihn in der neuen Version.
func (a *Agent) Aktualisieren(ctx context.Context) error {
	if a.lies().Zugang.ID == "" {
		return errors.New("Dieses Gerät ist noch nicht gekoppelt")
	}
	if !a.arbeit.TryLock() {
		return errors.New("Es läuft gerade schon eine Aufgabe")
	}
	a.setzeLauf(Lauf{Aktiv: true, Was: updateLaufText, Beginn: time.Now().Unix()})
	ende := func(err error) error {
		if err != nil {
			a.notiz(false, updateLaufText+": "+err.Error())
			_ = os.RemoveAll(a.updateOrdner())
		}
		a.setzeLauf(Lauf{})
		a.arbeit.Unlock()
		return err
	}
	_ = a.aendere(func(z *Zustand) { z.UpdateVersuch = time.Now().Unix() })
	pfad, version, err := a.holeUpdate(ctx)
	if err != nil {
		return ende(err)
	}
	a.notiz(true, fmt.Sprintf("Echtheit von Version %s geprüft, die Installation beginnt", version))
	if err := a.aendere(func(z *Zustand) { z.UpdateVon = a.Version }); err != nil {
		return ende(err)
	}
	// Bis zum Ende der Installation startet keine andere Aufgabe. Im Normalfall
	// kommt der Aufruf nicht zurück, weil der neue Dienst übernimmt.
	go func() {
		err := installiere(pfad)
		_ = a.aendere(func(z *Zustand) { z.UpdateVon = "" })
		if err == nil {
			err = errors.New("Der Dienst wurde nicht neu gestartet. Bitte das Gerät neu starten.")
		}
		_ = ende(err)
	}()
	return nil
}

// nachUpdate meldet nach dem Start, ob ein Update gelungen ist, und räumt auf.
func (a *Agent) nachUpdate(ctx context.Context) {
	if von := a.lies().UpdateVon; von != "" {
		if von == a.Version {
			a.notiz(false, updateLaufText+": Die Installation ist fehlgeschlagen, es läuft weiter die bisherige Version.")
		} else {
			a.notiz(true, fmt.Sprintf("Agent aktualisiert von %s auf %s", von, a.Version))
		}
		_ = a.aendere(func(z *Zustand) { z.UpdateVon = "" })
	}
	go func() { // unter Windows hält das Installationsprogramm die Datei noch kurz fest
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Minute):
		}
		if a.arbeit.TryLock() {
			defer a.arbeit.Unlock()
			_ = os.RemoveAll(a.updateOrdner())
		}
	}()
}

// autoUpdate installiert ein Update, wenn der Nutzer das an diesem Gerät eingeschaltet hat.
func (a *Agent) autoUpdate(ctx context.Context) {
	z := a.lies()
	a.mu.Lock()
	neu := a.neueVersion
	a.mu.Unlock()
	if !z.UpdateAuto || neu == "" || time.Since(time.Unix(z.UpdateVersuch, 0)) < updateAbstand {
		return
	}
	if _, _, err := eigenesPaket(); err != nil {
		return
	}
	_ = a.Aktualisieren(ctx) // Fehler stehen im Protokoll
}

// updateSicht ist die Anzeige für Kommandozeile und Windows-Programm.
func (a *Agent) updateSicht() map[string]any {
	grund := ""
	if _, _, err := eigenesPaket(); err != nil {
		grund = err.Error()
	}
	z := a.lies()
	a.mu.Lock()
	defer a.mu.Unlock()
	return map[string]any{"version": a.neueVersion, "automatisch": z.UpdateAuto, "hindernis": grund}
}
