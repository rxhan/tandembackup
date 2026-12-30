//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"tandembackup/internal/agent"
	agentweb "tandembackup/web/agent"
)

const dienstName = "TandemBackupAgent"

type handler struct{}

// Execute bedient die Windows-Dienststeuerung.
func (handler) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	s <- svc.Status{State: svc.StartPending}
	ctx, halt := context.WithCancel(context.Background())
	fertig := make(chan error, 1)
	go func() { fertig <- dienst(ctx) }()
	s <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-fertig:
			halt()
			if err != nil {
				return true, 1
			}
			return false, 0
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				s <- svc.Status{State: svc.StopPending}
				halt()
				select {
				case <-fertig:
				case <-time.After(20 * time.Second):
				}
				return false, 0
			}
		}
	}
}

func ohneBefehl() error {
	return errors.New(hilfe + "\n  dienst-installieren      Windows-Dienst einrichten und starten\n  dienst-entfernen")
}

func systemBefehl(arg []string) error {
	if arg[0] == "windows-dienst" { // so ruft die Dienststeuerung das Programm auf
		return svc.Run(dienstName, handler{})
	}
	if arg[0] == "oeffnen" || arg[0] == "oeffnen-erhoeht" {
		return oeffnen(arg[0] == "oeffnen")
	}
	m, err := mgr.Connect()
	if err != nil {
		return errors.New("Bitte als Administrator ausführen")
	}
	defer m.Disconnect()
	switch arg[0] {
	case "dienst-installieren":
		p, err := os.Executable()
		if err != nil {
			return err
		}
		s, err := m.OpenService(dienstName)
		if err != nil {
			s, err = m.CreateService(dienstName, p, mgr.Config{DisplayName: "TandemBackup Agent", Description: "Sichert dieses Gerät auf den eigenen Backup-Server.", StartType: mgr.StartAutomatic, DelayedAutoStart: true}, "windows-dienst")
			if err != nil {
				return err
			}
			if err := s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: time.Minute}}, 86400); err != nil {
				return err
			}
		}
		defer s.Close()
		if z, err := s.Query(); err == nil && z.State == svc.Running {
			return nil
		}
		return s.Start()
	case "dienst-stoppen":
		s, err := m.OpenService(dienstName)
		if err != nil {
			return nil //nolint:nilerr // nicht vorhanden
		}
		defer s.Close()
		return stoppe(s)
	case "dienst-entfernen":
		s, err := m.OpenService(dienstName)
		if err != nil {
			return nil //nolint:nilerr // schon entfernt
		}
		defer s.Close()
		return errors.Join(stoppe(s), s.Delete())
	}
	return errors.New(hilfe)
}

// stoppe wartet, bis der Dienst die Programmdatei freigibt.
func stoppe(s *mgr.Service) error {
	if z, err := s.Control(svc.Stop); err != nil && z.State != svc.StopPending {
		return nil // läuft nicht
	}
	for range 60 {
		if z, err := s.Query(); err != nil || z.State == svc.Stopped {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("Der Dienst lässt sich nicht anhalten")
}

// zeigeBrowser geht über den Explorer, damit der Browser ohne Administratorrechte startet.
func zeigeBrowser(link string) error {
	return exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), link).Start() //nolint:gosec // fester Aufruf
}

// mehrRechte startet den Befehl erneut über die Benutzerkontensteuerung, denn
// den Schlüssel der Oberfläche dürfen nur Administratoren lesen.
func mehrRechte() bool {
	if windows.GetCurrentProcessToken().IsElevated() {
		return false
	}
	p, err := os.Executable()
	if err != nil {
		return false
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	datei, _ := windows.UTF16PtrFromString(p)
	arg, _ := windows.UTF16PtrFromString("oeffnen-erhoeht")
	return windows.ShellExecute(0, verb, datei, arg, nil, windows.SW_SHOWMINIMIZED) == nil
}

// zeigeFehler nutzt ein Fenster, weil sich die Konsole aus dem Startmenü sofort schließt.
func zeigeFehler(err error) {
	t, _ := windows.UTF16PtrFromString(err.Error())
	k, _ := windows.UTF16PtrFromString("TandemBackup")
	_, _ = windows.MessageBox(0, t, k, windows.MB_ICONERROR)
}

func oberflaeche() http.Handler { return agentweb.Handler() }

func anmelden(r *http.Request) error {
	t, err := liesToken()
	r.Header.Set("X-TB-Token", t)
	return err
}

func liesToken() (string, error) {
	b, err := os.ReadFile(filepath.Join(ordner(), "agent.json"))
	if errors.Is(err, os.ErrPermission) {
		return "", errors.New("Bitte mit Administratorrechten ausführen")
	} else if err != nil {
		return "", errors.New("Der Agent-Dienst läuft noch nicht")
	}
	var z agent.Zustand
	err = json.Unmarshal(b, &z)
	return z.UIToken, err
}

func oeffnen(erhoehen bool) error {
	t, err := liesToken()
	if err != nil {
		if erhoehen && mehrRechte() {
			return nil
		}
		zeigeFehler(err)
		return err
	}
	link := "http://" + agent.UIAdresse + "/#" + t
	fmt.Println(link)
	return zeigeBrowser(link)
}
