//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const dienstName = "BruderBackupAgent"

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
	if ok, err := svc.IsWindowsService(); err == nil && ok {
		return svc.Run(dienstName, handler{})
	}
	return errors.New(hilfe + "\n  dienst-installieren      Windows-Dienst einrichten und starten\n  dienst-entfernen")
}

func systemBefehl(arg []string) error {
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
			s, err = m.CreateService(dienstName, p, mgr.Config{DisplayName: "BruderBackup Agent", Description: "Sichert dieses Gerät auf den eigenen Backup-Server.", StartType: mgr.StartAutomatic, DelayedAutoStart: true})
			if err != nil {
				return err
			}
			if err := s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: time.Minute}}, 86400); err != nil {
				return err
			}
		}
		defer s.Close()
		return s.Start()
	case "dienst-entfernen":
		s, err := m.OpenService(dienstName)
		if err != nil {
			return nil //nolint:nilerr // schon entfernt
		}
		defer s.Close()
		_, _ = s.Control(svc.Stop)
		return s.Delete()
	}
	return errors.New(hilfe)
}

func zeigeBrowser(link string) error {
	return exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", link).Start() //nolint:gosec // fester Aufruf
}
