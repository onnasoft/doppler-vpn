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
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The routes this process has added are written to a state file, so a later
// start can remove those a forced stop left behind. A forced stop (taskkill /F,
// a crash, a power loss) runs no Undo. The tunnel routes disappear with the
// adapter; the routes to the server and to bypass addresses do not, and they
// keep pointing at the gateway of the network that was in use.
var (
	routesMu  sync.Mutex
	routesSet = map[string]bool{} // "dest mask" of each route this process added
)

// stateFile is where the list of added routes is kept. Tests override it.
var stateFile = func() string {
	return filepath.Join(os.Getenv("ProgramData"), "doppler-vpn", "routes.txt")
}

// saveRoutesLocked writes the list of added routes. The caller holds routesMu.
func saveRoutesLocked() error {
	path := stateFile()
	if len(routesSet) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	keys := make([]string, 0, len(routesSet))
	for k := range routesSet {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(keys, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// RecoverRoutes removes the routes that an earlier process added and did not
// remove, as listed in the state file. It runs at the start of the daemon.
func RecoverRoutes() error {
	routesMu.Lock()
	defer routesMu.Unlock()
	data, err := os.ReadFile(stateFile())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("netcfg: read %s: %w", stateFile(), err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		// A route that is already gone makes route.exe fail; that is the goal.
		route("delete", f[0], "mask", f[1])
	}
	return os.Remove(stateFile())
}

// addRoute adds one IPv4 route and records it. An identical route left over
// from an earlier run is removed first, so the add does not fail on it.
func addRoute(dest, mask string, args ...string) error {
	routesMu.Lock()
	defer routesMu.Unlock()
	route("delete", dest, "mask", mask)
	if err := route(append([]string{"add", dest, "mask", mask}, args...)...); err != nil {
		return err
	}
	routesSet[dest+" "+mask] = true
	return saveRoutesLocked()
}

// delRoute removes one route and forgets it. A route that is already gone is
// not an error here, because the goal is that it is absent.
func delRoute(dest, mask string) error {
	routesMu.Lock()
	defer routesMu.Unlock()
	err := route("delete", dest, "mask", mask)
	delete(routesSet, dest+" "+mask)
	if serr := saveRoutesLocked(); serr != nil && err == nil {
		err = serr
	}
	return err
}

// On Windows the routes are changed with route.exe and the adapter with netsh.
// The route to the proxy comes from GetBestRoute and the adapter index from
// net.InterfaceByName, so no PowerShell is needed.

// Apply sets the address, the MTU and the DNS resolvers of the Wintun adapter,
// keeps a direct route to the proxy, and sends the IPv4 traffic into the tunnel.
func Apply(c Config) (*Setup, error) {
	s := &Setup{tun: c.TunName}
	gw, dev, err := directRoute(c.ServerIP)
	if err != nil {
		return nil, err
	}
	s.gw, s.dev, s.server = gw, dev, c.ServerIP
	s.direct = map[netip.Addr]bool{}

	// The adapter was created by tun.Open; it may take a moment to show up.
	tunIdx, err := waitIfIndex(c.TunName)
	if err != nil {
		return nil, err
	}

	steps := []struct {
		name string
		args []string
	}{
		{"address", []string{"interface", "ipv4", "add", "address", "name=" + c.TunName,
			"address=" + c.Address.Addr().String(), "mask=255.255.255.255"}},
		{"mtu", []string{"interface", "ipv4", "set", "subinterface", c.TunName,
			"mtu=" + strconv.Itoa(TunnelMTU), "store=active"}},
	}
	for _, st := range steps {
		if err := netsh(st.args...); err != nil {
			s.Undo()
			return nil, fmt.Errorf("netcfg: %s: %w", st.name, err)
		}
	}

	// The proxy keeps its direct route, so its own traffic stays off the tunnel.
	if err := routeAdd(c.ServerIP, gw, dev); err != nil {
		s.Undo()
		return nil, err
	}
	s.undo = append([]func() error{func() error { return routeDel(c.ServerIP, gw, dev) }}, s.undo...)

	// Two halves of the IPv4 space cover the default route without replacing it.
	tunGW := c.Address.Addr()
	for _, half := range []string{"0.0.0.0", "128.0.0.0"} {
		half := half
		if err := routeTo(half, "128.0.0.0", tunGW, strconv.Itoa(tunIdx)); err != nil {
			s.Undo()
			return nil, err
		}
		s.undo = append([]func() error{func() error {
			return delRoute(half, "128.0.0.0")
		}}, s.undo...)
	}

	if len(c.DNS) > 0 {
		if err := setDNS(c.TunName, c.DNS); err != nil {
			s.Undo()
			return nil, err
		}
	}
	// The tunnel carries IPv4 only, as on Linux. Without this, Windows sends IPv6
	// link-local and multicast packets into the adapter, and the server drops them.
	if err := disableIPv6(c.TunName); err != nil {
		log.Printf("netcfg: %v", err)
	}

	// The tunnel's resolvers must come first: the adapter gets the lowest metric.
	if err := netsh("interface", "ipv4", "set", "interface", "name="+c.TunName, "metric=1"); err != nil {
		s.Undo()
		return nil, fmt.Errorf("netcfg: metric: %w", err)
	}
	if err := s.SetDirect(c.Direct); err != nil {
		s.Undo()
		return nil, err
	}
	return s, nil
}

// disableIPv6 turns off the IPv6 binding of the adapter, which is what the
// Linux client does with a sysctl. Failure does not stop the tunnel: the server
// drops IPv6 anyway, and only the log gets noisier.
func disableIPv6(name string) error {
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		fmt.Sprintf("Disable-NetAdapterBinding -Name '%s' -ComponentID ms_tcpip6 -Confirm:$false", name)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("IPv6 binding on %s not disabled: %v: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// routeAdd and routeDel change one /32 route to addr through gw on the
// interface with index dev.
func routeAdd(addr, gw netip.Addr, dev string) error {
	return addRoute(addr.String(), "255.255.255.255", gwArg(gw), "if", dev)
}

func routeDel(addr, gw netip.Addr, dev string) error { // gw and dev are not needed to delete
	return delRoute(addr.String(), "255.255.255.255")
}

// gwArg is the gateway argument of route.exe; 0.0.0.0 means the destination is
// directly attached to the interface.
func gwArg(gw netip.Addr) string {
	if !gw.IsValid() {
		return "0.0.0.0"
	}
	return gw.String()
}

// routeTo adds a route for dest/mask through gw on the interface with index ifIdx.
func routeTo(dest, mask string, gw netip.Addr, ifIdx string) error {
	return addRoute(dest, mask, gwArg(gw), "metric", "1", "if", ifIdx)
}

// mibIPForwardRow is MIB_IPFORWARDROW from iphlpapi.h. Addresses are IPv4
// values as the kernel stores them (network byte order in memory).
type mibIPForwardRow struct {
	Dest, Mask, Policy, NextHop uint32
	IfIndex                     uint32
	Type, Proto, Age, NextHopAS uint32
	Metric1, Metric2, Metric3   uint32
	Metric4, Metric5            uint32
}

// directRoute returns the gateway and interface index that reach addr without
// the tunnel, using GetBestRoute. A direct route has no gateway, and then the
// returned gateway is the zero address.
func directRoute(addr netip.Addr) (netip.Addr, string, error) {
	if !addr.Is4() {
		return netip.Addr{}, "", fmt.Errorf("netcfg: %s is not an IPv4 address", addr)
	}
	var row mibIPForwardRow
	dest := binary.LittleEndian.Uint32(addr.AsSlice())
	r, _, _ := windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetBestRoute").Call(
		uintptr(dest), 0, uintptr(unsafe.Pointer(&row)))
	if r != 0 {
		return netip.Addr{}, "", fmt.Errorf("netcfg: no route reaches %s (error %d)", addr, r)
	}
	var gw netip.Addr
	if row.NextHop != 0 {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], row.NextHop)
		gw = netip.AddrFrom4(b)
	}
	return gw, strconv.FormatUint(uint64(row.IfIndex), 10), nil
}

// deviceExists reports whether an adapter called dev is still present.
func deviceExists(dev string) bool {
	_, err := net.InterfaceByName(dev)
	return err == nil
}

// waitIfIndex returns the index of the adapter called name, polling for up to
// ten seconds because the adapter may take a moment to appear after tun.Open.
func waitIfIndex(name string) (int, error) {
	var last error
	for i := 0; i < 20; i++ {
		ifc, err := net.InterfaceByName(name)
		if err == nil {
			return ifc.Index, nil
		}
		last = err
		time.Sleep(500 * time.Millisecond)
	}
	return 0, fmt.Errorf("netcfg: adapter %s did not appear: %w", name, last)
}

// setDNS points the adapter at servers and removes any other resolver it had.
func setDNS(name string, servers []netip.Addr) error {
	for i, a := range servers {
		args := []string{"interface", "ipv4", "add", "dnsservers", "name=" + name,
			"address=" + a.String(), "validate=no"}
		if i == 0 {
			args = []string{"interface", "ipv4", "set", "dnsservers", "name=" + name,
				"source=static", "address=" + a.String(), "validate=no"}
		} else {
			args = append(args, "index="+strconv.Itoa(i+1))
		}
		if err := netsh(args...); err != nil {
			return fmt.Errorf("netcfg: dns: %w", err)
		}
	}
	return nil
}

func route(args ...string) error {
	out, err := exec.Command("route", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("netcfg: route %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func netsh(args ...string) error {
	out, err := exec.Command("netsh", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("netcfg: netsh %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
