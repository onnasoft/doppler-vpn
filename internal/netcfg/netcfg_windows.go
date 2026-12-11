//go:build windows

package netcfg

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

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
			return route("delete", half, "mask", "128.0.0.0")
		}}, s.undo...)
	}

	if len(c.DNS) > 0 {
		if err := setDNS(c.TunName, c.DNS); err != nil {
			s.Undo()
			return nil, err
		}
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

// routeAdd and routeDel change one /32 route to addr through gw on the
// interface with index dev.
func routeAdd(addr, gw netip.Addr, dev string) error {
	return route("add", addr.String(), "mask", "255.255.255.255", gwArg(gw), "if", dev)
}

func routeDel(addr, gw netip.Addr, dev string) error { // gw and dev are not needed to delete
	return route("delete", addr.String(), "mask", "255.255.255.255")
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
	return route("add", dest, "mask", mask, gwArg(gw), "metric", "1", "if", ifIdx)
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
