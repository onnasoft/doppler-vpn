// Copyright (C) 2026 Julio Torres
//
// This file is part of Doppler VPN.
//
// Doppler VPN is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// Doppler VPN is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with Doppler VPN.  If not, see <https://www.gnu.org/licenses/>.

//go:build windows

package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/onnasoft/doppler-vpn/internal/ctl"
	"github.com/onnasoft/doppler-vpn/internal/netcfg"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName = "DopplerVPN"
	serviceDesc = "Doppler VPN client service: owns the TUN adapter and the routes"
)

// platformMain runs the service commands "install" and "remove", or the service
// itself when the Service Control Manager started the process. It returns true
// when it handled the run.
func platformMain(socket, group, tun string) bool {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "install":
			if err := install(); err != nil {
				log.Fatal(err)
			}
			return true
		case "remove":
			if err := remove(); err != nil {
				log.Fatal(err)
			}
			return true
		}
	}
	isService, err := svc.IsWindowsService()
	if err != nil || !isService {
		return false
	}
	logToFile()
	if err := svc.Run(serviceName, &handler{tun: tun}); err != nil {
		log.Fatal(err)
	}
	return true
}

// checkPrivileges requires an elevated process: the daemon changes adapters and routes.
func checkPrivileges() {
	if !windows.GetCurrentProcessToken().IsElevated() {
		log.Fatal("doppler-vpnd must run as Administrator (it configures the network)")
	}
}

// groupID is unused on Windows: the pipe's security descriptor controls access.
func groupID(string) int { return 0 }

// removeSocket is a no-op: a named pipe disappears with its last handle.
func removeSocket(string) {}

// logToFile sends the log of the service to ProgramData, because a service has
// no console.
func logToFile() {
	dir := filepath.Join(os.Getenv("ProgramData"), "doppler-vpn")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "doppler-vpnd.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(f)
}

// handler implements svc.Handler: it runs the daemon until the service stops.
type handler struct{ tun string }

func (h *handler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- serve(ctl.DefaultSocket, 0, h.tun, stop) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	for {
		select {
		case c := <-requests:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				close(stop)
				if err := <-done; err != nil {
					log.Printf("serve: %v", err)
					return false, 1
				}
				return false, 0
			}
		case err := <-done:
			if err != nil {
				log.Printf("serve: %v", err)
				return false, 1
			}
			return false, 0
		}
	}
}

// install registers the service to start with Windows. The service runs this
// executable with the default settings.
func install() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.CreateService(serviceName, exe, mgr.Config{
		DisplayName: "Doppler VPN",
		Description: serviceDesc,
		StartType:   mgr.StartAutomatic,
	})
	if err != nil {
		return err
	}
	return s.Close()
}

// remove deletes the registered service. A running service keeps running until
// it stops; it is removed from the list when it has stopped.
func remove() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.Delete()
}

// recoverLeftovers removes the routes that a forced stop of an earlier run left
// behind. Failure is logged and the daemon starts anyway.
func recoverLeftovers() {
	if err := netcfg.RecoverRoutes(); err != nil {
		log.Printf("recover routes: %v", err)
	}
}
