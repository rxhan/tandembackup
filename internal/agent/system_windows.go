//go:build windows

package agent

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

// StandardOrdner ist der Ort für Zustand und Passwort.
var StandardOrdner = filepath.Join(os.Getenv("ProgramData"), "TandemBackup")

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

// Zwei Named Pipes, beide nicht aus dem Netz erreichbar (NU). Die erste öffnen
// nur SYSTEM und Administratoren mit erhöhten Rechten, die zweite jeder am Gerät
// angemeldete Benutzer (IU). Ihm fehlt das Recht 0x4, eigene Instanzen der Pipe
// anzulegen und sich so als Dienst auszugeben.
const (
	pipeAlle     = `\\.\pipe\TandemBackup`
	pipeOffen    = `\\.\pipe\TandemBackup-Status`
	rechteAlle   = "D:P(D;;GA;;;NU)(A;;GA;;;SY)(A;;GA;;;BA)"
	rechteOffen  = "D:P(D;;GA;;;NU)(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x12019b;;;IU)"
	lesenSchreib = 0x12019b
)

// DienstName ist der Name des Windows-Dienstes.
const DienstName = "TandemBackupAgent"

func horchen(string) (alle, offen net.Listener, err error) {
	if alle, err = winio.ListenPipe(pipeAlle, &winio.PipeConfig{SecurityDescriptor: rechteAlle}); err != nil {
		return nil, nil, err
	}
	if offen, err = winio.ListenPipe(pipeOffen, &winio.PipeConfig{SecurityDescriptor: rechteOffen}); err != nil {
		return nil, nil, errors.Join(err, alle.Close())
	}
	return alle, offen, nil
}

// Verbinden öffnet die Verbindung zum Dienst. Vorher prüft es, dass am anderen
// Ende wirklich der Dienst sitzt: Ein fremdes Programm könnte die Pipe angelegt
// haben, solange der Dienst nicht läuft.
func Verbinden(_ string, offen bool) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		pfad := pipeAlle
		if offen {
			pfad = pipeOffen
		}
		ctx, halt := context.WithTimeout(ctx, 5*time.Second)
		defer halt()
		c, err := winio.DialPipeAccess(ctx, pfad, lesenSchreib)
		if err != nil {
			return nil, err
		}
		if err := echterDienst(c); err != nil {
			return nil, errors.Join(err, c.Close())
		}
		return c, nil
	}
}

func echterDienst(c net.Conn) error {
	f, ok := c.(interface{ Fd() uintptr })
	if !ok {
		return errors.New("Pipe ohne Kennung")
	}
	var server uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(f.Fd()), &server); err != nil {
		return err
	}
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseServiceHandle(m) }()
	n, err := windows.UTF16PtrFromString(DienstName)
	if err != nil {
		return err
	}
	s, err := windows.OpenService(m, n, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseServiceHandle(s) }()
	var z windows.SERVICE_STATUS_PROCESS
	var l uint32
	if err := windows.QueryServiceStatusEx(s, windows.SC_STATUS_PROCESS_INFO, (*byte)(unsafe.Pointer(&z)), uint32(unsafe.Sizeof(z)), &l); err != nil { //nolint:gosec // so verlangt es Windows
		return err
	}
	if z.ProcessId == 0 || z.ProcessId != server {
		return errors.New("Die Pipe gehört nicht dem Dienst")
	}
	return nil
}
