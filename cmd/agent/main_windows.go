//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"tandembackup/internal/agent"
)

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
		return svc.Run(agent.DienstName, handler{})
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
		s, err := m.OpenService(agent.DienstName)
		if err != nil {
			s, err = m.CreateService(agent.DienstName, p, mgr.Config{DisplayName: "TandemBackup Agent", Description: "Sichert dieses Gerät auf den eigenen Backup-Server.", StartType: mgr.StartAutomatic, DelayedAutoStart: true}, "windows-dienst")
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
		s, err := m.OpenService(agent.DienstName)
		if err != nil {
			return nil //nolint:nilerr // nicht vorhanden
		}
		defer s.Close()
		return stoppe(s)
	case "dienst-entfernen":
		s, err := m.OpenService(agent.DienstName)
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
