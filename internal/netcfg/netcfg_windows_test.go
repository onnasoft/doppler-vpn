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

package netcfg

import (
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onnasoft/doppler-vpn/internal/tun"
)

// TestApplyAndUndoOnWindows configures a real Wintun adapter and checks the
// routes it creates, then undoes everything. It changes the routing table, so it
// runs only when DOPPLER_NETCFG_WINDOWS_TEST=1 and the process is elevated.
func TestApplyAndUndoOnWindows(t *testing.T) {
	if os.Getenv("DOPPLER_NETCFG_WINDOWS_TEST") != "1" {
		t.Skip("set DOPPLER_NETCFG_WINDOWS_TEST=1 to change the routing table")
	}
	const name = "dv-nc-test"
	dev, err := tun.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()

	server := netip.MustParseAddr("1.1.1.1")
	direct := netip.MustParseAddr("8.8.8.8")
	s, err := Apply(Config{
		TunName:  name,
		Address:  netip.MustParsePrefix("10.66.0.2/32"),
		ServerIP: server,
		DNS:      PublicResolvers,
		Direct:   []netip.Addr{direct},
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	routes := [][2]string{
		{"0.0.0.0", "128.0.0.0"},
		{"128.0.0.0", "128.0.0.0"},
		{server.String(), "255.255.255.255"},
		{direct.String(), "255.255.255.255"},
	}
	for _, r := range routes {
		if got := countRoutes(t, r[0], r[1]); got < 1 {
			t.Errorf("after Apply: no route %s mask %s", r[0], r[1])
		}
	}

	if err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	for _, r := range routes {
		if got := countRoutes(t, r[0], r[1]); got != 0 {
			t.Errorf("after Undo: route %s mask %s still present (%d)", r[0], r[1], got)
		}
	}
}

// countRoutes counts the IPv4 routes with destination dest and mask mask in
// the output of route print. route print does not need any PowerShell module.
func countRoutes(t *testing.T, dest, mask string) int {
	t.Helper()
	out, err := exec.Command("route", "print", "-4").CombinedOutput()
	if err != nil {
		t.Fatalf("route print: %v: %s", err, out)
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == dest && f[1] == mask {
			n++
		}
	}
	return n
}

// TestRecoverAfterForcedStop simulates a daemon that dies without Undo: the
// adapter goes away, the routes to the server and to a direct address stay.
// RecoverRoutes, run by the next start, must remove them.
func TestRecoverAfterForcedStop(t *testing.T) {
	if os.Getenv("DOPPLER_NETCFG_WINDOWS_TEST") != "1" {
		t.Skip("set DOPPLER_NETCFG_WINDOWS_TEST=1 to change the routing table")
	}
	saved := stateFile
	path := filepath.Join(t.TempDir(), "routes.txt") // computed once: TempDir makes a new directory per call
	stateFile = func() string { return path }
	defer func() { stateFile = saved }()

	const name = "dv-rec-test"
	dev, err := tun.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	server := netip.MustParseAddr("1.1.1.1")
	direct := netip.MustParseAddr("8.8.8.8")
	if _, err := Apply(Config{
		TunName:  name,
		Address:  netip.MustParsePrefix("10.66.0.2/32"),
		ServerIP: server,
		DNS:      PublicResolvers,
		Direct:   []netip.Addr{direct},
	}); err != nil {
		dev.Close()
		t.Fatalf("Apply: %v", err)
	}
	// The process dies here: no Undo. Closing the adapter is what the kernel does.
	dev.Close()

	if countRoutes(t, server.String(), "255.255.255.255") == 0 {
		t.Fatal("expected the server route to survive the forced stop")
	}
	if err := RecoverRoutes(); err != nil {
		t.Fatalf("RecoverRoutes: %v", err)
	}
	for _, r := range [][2]string{{server.String(), "255.255.255.255"}, {direct.String(), "255.255.255.255"}, {"0.0.0.0", "128.0.0.0"}, {"128.0.0.0", "128.0.0.0"}} {
		if got := countRoutes(t, r[0], r[1]); got != 0 {
			t.Errorf("after recovery: route %s mask %s still present (%d)", r[0], r[1], got)
		}
	}
	if _, err := os.Stat(stateFile()); !os.IsNotExist(err) {
		t.Errorf("state file not removed after recovery: %v", err)
	}
}
