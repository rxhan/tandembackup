// Package lager verwaltet den Datenträger: Kennung, Repositories, Rückfallstände.
package lager

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const kennung = ".tandembackup-datentraeger"

// Typen in Schreibreihenfolge von restic.
var Typen = []string{"keys", "data", "index", "snapshots"}

// Reserve bleibt immer frei, damit Aufräumen noch möglich ist.
const Reserve = 1 << 30

var (
	// ErrFehlt heißt: Der Datenträger ist nicht eingehängt.
	ErrFehlt = errors.New("Der Backup-Datenträger ist nicht eingehängt. Es wird nichts geschrieben. Bitte Kabel und Einhängepunkt prüfen und den Node neu starten")
	// ErrVoll heißt: Die Reserve ist erreicht.
	ErrVoll = errors.New("Der Backup-Datenträger ist voll. Vorhandene Sicherungen bleiben erhalten")

	idRE    = regexp.MustCompile(`^[a-z0-9]{16}$`)
	dateiRE = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// GueltigeID prüft eine Repository-Kennung.
func GueltigeID(s string) bool { return idRE.MatchString(s) }

// GueltigeDatei prüft einen Dateinamen (SHA-256).
func GueltigeDatei(s string) bool { return dateiRE.MatchString(s) }

// Knapp warnt, bevor die Reserve erreicht ist.
const Knapp = Reserve + 5e9

// Voll heißt: Größere Sicherungen scheitern, auch wenn noch etwas Platz da ist.
func (i Info) Voll() bool { return i.Gesamt > 0 && i.Frei < Reserve+500e6 }

// Nutzbar ist der freie Platz ohne Reserve in GB.
func (i Info) Nutzbar() string {
	return fmt.Sprintf("%.1f", float64(max(i.Frei, Reserve)-Reserve)/1e9)
}

// Lager ist der Backup-Datenträger.
type Lager struct{ Wurzel string }

// Bereit prüft vor jedem Schreiben, ob wirklich der richtige Datenträger da ist.
func (l Lager) Bereit() error {
	if _, err := os.Stat(filepath.Join(l.Wurzel, kennung)); err != nil {
		return ErrFehlt
	}
	return nil
}

// Info beschreibt den Datenträger für den Assistenten.
type Info struct {
	Eingerichtet bool   `json:"eingerichtet"`
	Gesamt       uint64 `json:"gesamt"`
	Frei         uint64 `json:"frei"`
	SDKarte      bool   `json:"sd_karte"`
	System       bool   `json:"systemdatentraeger"`
	Problem      string `json:"problem,omitempty"`
}

// Untersuchen prüft Ort, Platz und Eignung, ohne etwas dauerhaft zu ändern.
func (l Lager) Untersuchen() Info {
	i := Info{Eingerichtet: l.Bereit() == nil}
	var s unix.Statfs_t
	if err := unix.Statfs(l.Wurzel, &s); err != nil {
		i.Problem = "Der Ordner ist nicht erreichbar. Bitte TB_SPEICHER in der Datei .env prüfen."
		return i
	}
	i.Gesamt, i.Frei = s.Blocks*uint64(s.Bsize), s.Bavail*uint64(s.Bsize) //nolint:gosec // positiv
	var a, b unix.Stat_t
	if unix.Stat(l.Wurzel, &a) == nil {
		ziel, _ := os.Readlink(fmt.Sprintf("/sys/dev/block/%d:%d", unix.Major(a.Dev), unix.Minor(a.Dev)))
		i.SDKarte = strings.Contains(ziel, "/mmcblk")
		// /etc/hosts bindet Docker vom Systemdatenträger ein.
		i.System = unix.Stat("/etc/hosts", &b) == nil && a.Dev == b.Dev
	}
	probe := filepath.Join(l.Wurzel, ".tb-probe")
	defer os.Remove(probe)
	defer os.Remove(probe + "2")
	if err := os.WriteFile(probe, []byte("x"), 0o600); err != nil {
		i.Problem = "In den Ordner kann nicht geschrieben werden. Auf dem Host ausführen: sudo chown 10001:10001 <Ordner>"
	} else if err := os.Link(probe, probe+"2"); err != nil {
		i.Problem = "Das Dateisystem unterstützt keine Hardlinks (z. B. exFAT oder FAT32). Bitte mit ext4 formatieren. Dabei gehen vorhandene Daten verloren."
	}
	return i
}

// Einrichten legt Kennung und Ordner an.
func (l Lager) Einrichten() error {
	if i := l.Untersuchen(); i.Problem != "" {
		return errors.New(i.Problem)
	}
	for _, o := range []string{"eigene", "gast", "rueckfall"} {
		if err := os.MkdirAll(filepath.Join(l.Wurzel, o), 0o700); err != nil {
			return err
		}
	}
	return Schreibe(filepath.Join(l.Wurzel, kennung), []byte("Dieser Datenträger gehört zu TandemBackup. Datei nicht löschen.\n"))
}

// Schreibe ersetzt eine Datei sicher gegen Stromausfall.
func Schreibe(ziel string, inhalt []byte) error {
	f, err := os.CreateTemp(filepath.Dir(ziel), ".tb-neu-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(inhalt)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), ziel); err != nil {
		return err
	}
	return SyncOrdner(filepath.Dir(ziel))
}

// SyncOrdner schreibt Verzeichniseinträge auf den Datenträger.
func SyncOrdner(o string) error {
	d, err := os.Open(o)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// Frei liefert den nutzbaren Platz ohne Reserve.
func (l Lager) Frei() int64 {
	var s unix.Statfs_t
	if unix.Statfs(l.Wurzel, &s) != nil {
		return 0
	}
	return int64(s.Bavail)*s.Bsize - Reserve //nolint:gosec // reale Größen
}

// Repo ist der Ordner eines Repositorys.
func (l Lager) Repo(art, id string) string { return filepath.Join(l.Wurzel, art, id) }

// Pfad ist der Ort einer Repository-Datei.
func Pfad(repo, typ, name string) string {
	if typ == "data" {
		return filepath.Join(repo, typ, name[:2], name)
	}
	return filepath.Join(repo, typ, name)
}

// Liste liest alle Dateien eines Typs mit Größe.
func Liste(repo, typ string) (map[string]int64, error) {
	m := map[string]int64{}
	err := filepath.WalkDir(filepath.Join(repo, typ), func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !GueltigeDatei(d.Name()) {
			return nil
		}
		i, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // gleichzeitig gelöschtes Lock o. Ä.
		}
		if err == nil {
			m[d.Name()] = i.Size()
		}
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	return m, err
}

// Pruefsumme vergleicht Inhalt und Dateiname.
func Pruefsumme(pfad string) (bool, error) {
	f, err := os.Open(pfad)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return hex.EncodeToString(h.Sum(nil)) == filepath.Base(pfad), nil
}

// Ersetzen schreibt eine reparierte Datei nur, wenn die Prüfsumme stimmt.
func Ersetzen(pfad string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(pfad), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(pfad), ".tb-neu-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), r)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != filepath.Base(pfad) {
		return errors.New("die andere Kopie ist ebenfalls beschädigt")
	}
	// Das Alter bleibt: Daran erkennt die Weiterleitung Reste abgebrochener Sicherungen.
	if i, err := os.Stat(pfad); err == nil {
		_ = os.Chtimes(f.Name(), i.ModTime(), i.ModTime())
	}
	if err := os.Rename(f.Name(), pfad); err != nil {
		return err
	}
	return SyncOrdner(filepath.Dir(pfad))
}

// Festhalten legt einen Rückfallstand aus Hardlinks an. Er ist selbst ein
// vollständiges restic-Repository.
func (l Lager) Festhalten(art, id string, jetzt time.Time) error {
	if err := l.Bereit(); err != nil {
		return err
	}
	quelle := l.Repo(art, id)
	basis := filepath.Join(l.Wurzel, "rueckfall", art+"-"+id)
	ziel := filepath.Join(basis, jetzt.UTC().Format("20060102T150405Z"))
	if err := os.MkdirAll(ziel+".unfertig", 0o700); err != nil {
		return err
	}
	err := filepath.WalkDir(quelle, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(quelle, p)
		neu := filepath.Join(ziel+".unfertig", rel)
		switch {
		case d.IsDir() && rel == "locks":
			if err := os.MkdirAll(neu, 0o700); err != nil {
				return err
			}
			return filepath.SkipDir
		case d.IsDir():
			return os.MkdirAll(neu, 0o700)
		case rel == "config" || GueltigeDatei(d.Name()):
			return os.Link(p, neu) //nolint:gosec // Link folgt keinem Symlink, Ordner gehört nur dem Node
		}
		return nil
	})
	if err != nil {
		return errors.Join(fmt.Errorf("Rückfallstand: %w", err), os.RemoveAll(ziel+".unfertig"))
	}
	if err := os.Rename(ziel+".unfertig", ziel); err != nil {
		return err
	}
	return SyncOrdner(basis)
}

// Ausmisten löscht Rückfallstände, die älter als die Frist sind.
func (l Lager) Ausmisten(tage int, jetzt time.Time) error {
	if err := l.Bereit(); err != nil {
		return err
	}
	alle, err := filepath.Glob(filepath.Join(l.Wurzel, "rueckfall", "*", "*"))
	if err != nil {
		return err
	}
	for _, p := range alle {
		t, err := time.Parse("20060102T150405Z", filepath.Base(p))
		if err != nil || jetzt.Sub(t) > time.Duration(tage)*24*time.Hour {
			if err := os.RemoveAll(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// Belegung misst den Platz je Bereich. Mehrfach verlinkte Dateien zählen nur
// einmal, Rückfallstände nur mit dem, was sie zusätzlich belegen.
func (l Lager) Belegung() (map[string]int64, error) {
	b := map[string]int64{"eigene": 0, "gast": 0, "rueckfall": 0}
	gesehen := map[uint64]struct{}{}
	for _, o := range []string{"eigene", "gast", "rueckfall"} {
		err := filepath.WalkDir(filepath.Join(l.Wurzel, o), func(_ string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				return nil
			}
			i, err := d.Info()
			if err != nil {
				return nil //nolint:nilerr // gerade gelöscht
			}
			s, ok := i.Sys().(*syscall.Stat_t)
			if !ok {
				return nil
			}
			if s.Nlink > 1 {
				if _, da := gesehen[s.Ino]; da {
					return nil
				}
				gesehen[s.Ino] = struct{}{}
			}
			b[o] += i.Size()
			return nil
		})
		if err != nil {
			return b, err
		}
	}
	return b, nil
}
