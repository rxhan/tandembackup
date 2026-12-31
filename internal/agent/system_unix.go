//go:build !windows

package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
)

// StandardOrdner ist der Ort für Zustand und Passwort.
const StandardOrdner = "/var/lib/tandembackup-agent"

var backupZusatz []string

func system() string {
	if IstPVE() {
		return "proxmox"
	}
	return "linux"
}

func schutzOrdner(o string) error {
	if err := os.MkdirAll(o, 0o700); err != nil {
		return err
	}
	return os.Chmod(o, 0o700) //nolint:gosec // Ordner braucht x
}

func beende(p *os.Process) error { return p.Signal(syscall.SIGINT) }

func verstecken(*exec.Cmd) {}

// Fragt dpkg nur einmal je Programmlauf.
var alsPaket = sync.OnceValue(func() bool {
	p, err := os.Executable()
	return err == nil && exec.Command("dpkg", "-S", p).Run() == nil //nolint:gosec // eigener Pfad
})

// paketFuerSystem nennt das passende Paket, wenn der Agent als Debian-Paket installiert ist.
func paketFuerSystem() (string, func(name, version string) bool, error) {
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return "", nil, errors.New("Updates aus dem Agent brauchen ein System mit systemd")
	}
	if !alsPaket() {
		return "", nil, errors.New("Dieser Agent wurde nicht als Paket installiert. Bitte von Hand aktualisieren.")
	}
	return "tandembackup-agent_" + runtime.GOARCH + ".deb", func(name, version string) bool {
		return name == "tandembackup-agent_"+version+"_"+runtime.GOARCH+".deb"
	}, nil
}

// installierePaket lässt dpkg in einer eigenen Einheit von systemd laufen. Als
// Kind dieses Dienstes würde es beendet, sobald das Paket den Dienst neu startet.
// Bei „oneshot“ wartet systemd-run auf das Ende, auch ohne D-Bus.
func installierePaket(pfad string) error {
	b, err := exec.Command("systemd-run", "--quiet", "--collect", "--property=Type=oneshot", "--unit=tandembackup-update", "--setenv=PATH=/usr/sbin:/usr/bin:/sbin:/bin", "--", "dpkg", "--install", pfad).CombinedOutput() //nolint:gosec // geprüftes Paket im geschützten Ordner
	if err != nil {
		return fmt.Errorf("Die Installation ist fehlgeschlagen, Einzelheiten: journalctl -u tandembackup-update. %s %w", bytes.TrimSpace(b), err)
	}
	return nil
}

func socket(o string) string { return filepath.Join(o, "agent.sock") }

// horchen öffnet den Socket im Ordner, den nur root betreten darf.
func horchen(o string) (alle, offen net.Listener, err error) {
	if c, err := net.Dial("unix", socket(o)); err == nil {
		_ = c.Close()
		return nil, nil, errors.New("Der Agent-Dienst läuft schon")
	}
	if err := os.Remove(socket(o)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	l, err := net.Listen("unix", socket(o))
	if err != nil {
		return nil, nil, err
	}
	return l, nil, os.Chmod(socket(o), 0o600)
}

// Verbinden öffnet die Verbindung der Kommandozeile zum Dienst.
func Verbinden(o string, _ bool) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket(o))
	}
}
