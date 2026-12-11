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

// Command doppler-vpnd is the privileged service of the Doppler VPN client. It
// owns the TUN device and the network settings, and answers the GUI or CLI on
// a control channel: a Unix socket on Linux (only members of its group can
// connect) or a named pipe on Windows, where it runs as a Windows service.
package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/onnasoft/doppler-vpn/internal/ctl"
	"github.com/onnasoft/doppler-vpn/internal/session"
)

func main() {
	socket := flag.String("socket", ctl.DefaultSocket, "control socket (Linux) or named pipe (Windows)")
	group := flag.String("group", "doppler-vpn", "Linux group allowed to use the socket (ignored on Windows)")
	tun := flag.String("tun", "doppler-vpn0", "TUN interface name")
	flag.Parse()

	if platformMain(*socket, *group, *tun) {
		return
	}
	checkPrivileges()
	gid := groupID(*group)

	stop := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		close(stop)
	}()
	if err := serve(*socket, gid, *tun, stop); err != nil {
		log.Fatal(err)
	}
	removeSocket(*socket)
}

// serve listens on the control channel until stop is closed. It then restores
// the network, so a stopped daemon leaves the machine as it found it.
func serve(socket string, gid int, tun string, stop <-chan struct{}) error {
	recoverLeftovers()
	m := session.New(session.SystemDeps())
	l, err := ctl.Listen(socket, gid)
	if err != nil {
		return err
	}
	log.Printf("listening on %s", socket)

	done := make(chan error, 1)
	go func() { done <- ctl.NewServer(m, tun).Serve(l) }()

	select {
	case err := <-done:
		return err
	case <-stop:
	}
	log.Print("stopping: restoring the network")
	if err := m.Disconnect(); err != nil {
		log.Printf("disconnect: %v", err)
	}
	// On Windows a blocked Accept does not end when the listener closes, so the
	// caller does not wait for Serve to return.
	l.Close()
	return nil
}
