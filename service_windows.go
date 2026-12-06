//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "Stockroom"

func isService() bool {
	ok, _ := svc.IsWindowsService()
	return ok
}

type handler struct {
	run func(stop <-chan struct{}) error
}

func (h *handler) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- h.run(stop) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				close(stop)
				<-done
				return false, 0
			}
		case err := <-done:
			if err != nil {
				fmt.Println(err)
				return true, 1
			}
			return false, 0
		}
	}
}

func runService(run func(stop <-chan struct{}) error) error {
	return svc.Run(serviceName, &handler{run})
}

func installService(args []string, port string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.Abs(exe)
	m, err := mgr.Connect()
	if err != nil {
		return errors.New("installing a service needs administrator rights: open Command Prompt with \"Run as administrator\" and try again")
	}
	defer m.Disconnect()
	if s, err := m.OpenService(serviceName); err == nil {
		s.Close()
		return errors.New("the Stockroom service is already installed (to reinstall, run with --uninstall-service first)")
	}
	s, err := m.CreateService(serviceName, exe, mgr.Config{
		DisplayName:      "Stockroom inventory",
		Description:      "Stockroom inventory software. Open http://localhost:" + port + "/ in a browser.",
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
	}, args...)
	if err != nil {
		return fmt.Errorf("can't install the service: %w", err)
	}
	defer s.Close()
	// Restart it if it ever stops unexpectedly.
	s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
	}, 24*60*60)
	// Let other computers on the network reach it.
	exec.Command("netsh", "advfirewall", "firewall", "add", "rule", "name=Stockroom", "dir=in", "action=allow",
		"protocol=TCP", "localport="+port).Run()
	if err := s.Start(); err != nil {
		return fmt.Errorf("installed, but it didn't start: %w", err)
	}
	return nil
}

func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return errors.New("removing a service needs administrator rights: open Command Prompt with \"Run as administrator\" and try again")
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return errors.New("the Stockroom service isn't installed")
	}
	defer s.Close()
	if st, err := s.Control(svc.Stop); err == nil {
		for i := 0; i < 20 && st.State != svc.Stopped; i++ {
			time.Sleep(500 * time.Millisecond)
			st, _ = s.Query()
		}
	}
	exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name=Stockroom").Run()
	return s.Delete()
}
