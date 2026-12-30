//go:build !windows

package agent

import (
	"os"
	"os/exec"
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
