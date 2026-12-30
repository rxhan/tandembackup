//go:build !windows

package agent

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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

func laufwerke() []string { return []string{"/"} }

// Ohne Weboberfläche: Bedient wird der Agent über die Kommandozeile.
const mitWeb = false

func socket(o string) string { return filepath.Join(o, "agent.sock") }

// horchen öffnet den Socket im Ordner, den nur root betreten darf.
func horchen(o string) (net.Listener, error) {
	if c, err := net.Dial("unix", socket(o)); err == nil {
		_ = c.Close()
		return nil, errors.New("Der Agent-Dienst läuft schon")
	}
	if err := os.Remove(socket(o)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l, err := net.Listen("unix", socket(o))
	if err != nil {
		return nil, err
	}
	return l, os.Chmod(socket(o), 0o600)
}

// Verbinden öffnet die Verbindung der Kommandozeile zum Dienst.
func Verbinden(o string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket(o))
	}
}
