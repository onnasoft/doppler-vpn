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
