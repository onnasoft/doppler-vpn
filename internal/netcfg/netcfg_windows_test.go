//go:build windows

package netcfg

import (
	"net/netip"
	"os"
	"os/exec"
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
