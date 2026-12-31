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

const setup = "tandembackup-agent-setup.exe"

// paketFuerSystem nennt das Installationsprogramm, wenn der Agent damit installiert wurde.
func paketFuerSystem() (string, func(name, version string) bool, error) {
	p, err := os.Executable()
	if err != nil {
		return "", nil, err
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), "deinstallieren.exe")); err != nil {
		return "", nil, errors.New("Dieser Agent wurde nicht als Paket installiert. Bitte von Hand aktualisieren.")
	}
	return setup, func(name, _ string) bool { return name == setup }, nil
}

// installierePaket startet das Installationsprogramm ohne Fragen im bisherigen
// Ordner. Es läuft weiter, wenn es diesen Dienst anhält.
func installierePaket(pfad string) error {
	p, err := os.Executable()
	if err != nil {
		return err
	}
	c := exec.Command(pfad) //nolint:gosec // geprüftes Paket im geschützten Ordner
	// /D muss am Ende stehen und darf keine Anführungszeichen haben.
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `"` + pfad + `" /S /D=` + filepath.Dir(p)}
	if err := c.Run(); err != nil {
		return fmt.Errorf("Die Installation ist fehlgeschlagen: %w", err)
	}
	return nil
}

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

// pipe legt eine Named Pipe an. Nach einem Update hält ein noch laufender Aufruf
// die bisherige Pipe kurz fest, deshalb mehrere Versuche.
func pipe(name, rechte string) (l net.Listener, err error) {
	for range 60 {
		if l, err = winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: rechte}); err == nil {
			return l, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return nil, err
}

func horchen(string) (alle, offen net.Listener, err error) {
	if alle, err = pipe(pipeAlle, rechteAlle); err != nil {
		return nil, nil, err
	}
	if offen, err = pipe(pipeOffen, rechteOffen); err != nil {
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
