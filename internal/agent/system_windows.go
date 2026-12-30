//go:build windows

package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// StandardOrdner ist der Ort für Zustand und Passwort.
var StandardOrdner = filepath.Join(os.Getenv("ProgramData"), "BruderBackup")

// Schattenkopien (VSS) sichern auch geöffnete Dateien.
var backupZusatz = []string{"--use-fs-snapshot"}

func system() string { return "windows" }

// schutzOrdner erlaubt nur SYSTEM und Administratoren den Zugriff.
func schutzOrdner(o string) error {
	if err := os.MkdirAll(o, 0o700); err != nil {
		return err
	}
	c := exec.Command("icacls", o, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F")
	verstecken(c)
	if b, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("Zugriffsrechte: %w: %s", err, b)
	}
	return nil
}

func beende(p *os.Process) error { return p.Kill() }

func verstecken(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

func laufwerke() (l []string) {
	for b := 'A'; b <= 'Z'; b++ {
		if _, err := os.Stat(string(b) + `:\`); err == nil {
			l = append(l, string(b)+`:\`)
		}
	}
	return l
}
