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

//go:build !windows

package main

import (
	"log"
	"os"
	"os/user"
	"strconv"
)

// platformMain handles platform-only commands. It returns true when it did.
// Linux runs the daemon under systemd, so there is none.
func platformMain(string, string, string) bool { return false }

func checkPrivileges() {
	if os.Geteuid() != 0 {
		log.Fatal("doppler-vpnd must run as root (it configures the network)")
	}
}

// groupID returns the numeric id of the group that may use the socket.
func groupID(name string) int {
	g, err := user.LookupGroup(name)
	if err != nil {
		log.Fatal(err)
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		log.Fatal(err)
	}
	return gid
}

func removeSocket(path string) { os.Remove(path) }

// recoverLeftovers is a no-op on Linux: the routes and the TUN device are
// removed with the process, as the kernel does for them.
func recoverLeftovers() {}
