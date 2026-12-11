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

//go:build linux

package netcfg

import (
	"net/netip"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestRouteArgs(t *testing.T) {
	addr := netip.MustParseAddr("198.51.100.7")
	gw := netip.MustParseAddr("192.168.1.1")
	if got, want := routeArgs("add", addr, gw, "eth0"),
		[]string{"route", "add", "198.51.100.7/32", "via", "192.168.1.1", "dev", "eth0"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("with gateway: %v", got)
	}
	if got, want := routeArgs("del", addr, netip.Addr{}, "eth0"),
		[]string{"route", "del", "198.51.100.7/32", "dev", "eth0"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("direct device: %v", got)
	}
}

// TestDirectRoutesInNamespace changes the routing table, so it runs only when
// DOPPLER_NETCFG_ROOT_TEST=1 is set, as root, inside a network namespace whose
// default route goes through a dummy device (see the README's Tests section).
func TestDirectRoutesInNamespace(t *testing.T) {
	if os.Getenv("DOPPLER_NETCFG_ROOT_TEST") != "1" || os.Geteuid() != 0 {
		t.Skip("set DOPPLER_NETCFG_ROOT_TEST=1 and run as root in a test namespace")
	}
	const tun = "dpltest0"
	if err := ip("link", "add", tun, "type", "dummy"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { exec.Command("ip", "link", "del", tun).Run() })

	server := netip.MustParseAddr("192.0.2.10")
	first := netip.MustParseAddr("198.51.100.7")
	second := netip.MustParseAddr("198.51.100.8")
	s, err := Apply(Config{
		TunName:  tun,
		Address:  netip.MustParsePrefix("10.66.0.2/32"),
		ServerIP: server,
		Direct:   []netip.Addr{first, server},
	})
	if err != nil {
		t.Fatal(err)
	}
	routeOf := func(a netip.Addr) string {
		out, _ := exec.Command("ip", "-4", "route", "show", a.String()+"/32").CombinedOutput()
		return strings.TrimSpace(string(out))
	}
	if r := routeOf(first); !strings.Contains(r, "dev ") || strings.Contains(r, tun) {
		t.Fatalf("direct route to %s = %q", first, r)
	}
	if r := routeOf(server); strings.Contains(r, tun) || r == "" {
		t.Fatalf("proxy route = %q", r)
	}

	if err := s.SetDirect([]netip.Addr{second}); err != nil {
		t.Fatal(err)
	}
	if r := routeOf(first); r != "" {
		t.Fatalf("route to %s not removed: %q", first, r)
	}
	if r := routeOf(second); r == "" {
		t.Fatalf("route to %s not added", second)
	}

	if err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if r := routeOf(second); r != "" {
		t.Fatalf("route to %s left after Undo: %q", second, r)
	}
	if err := s.SetDirect([]netip.Addr{first}); err == nil {
		t.Fatal("SetDirect after Undo accepted")
	}
}
