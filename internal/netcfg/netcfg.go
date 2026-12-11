// Package netcfg sets the address, routes and DNS resolvers of the client while
// the tunnel is up, using ip(8) and /etc/resolv.conf. It needs CAP_NET_ADMIN.
// Every change it makes is recorded so Undo can reverse it.
package netcfg

import (
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// TunnelMTU is the MTU of the TUN interface while the tunnel is up.
const TunnelMTU = 1280

// resolvConf is the file that names the system resolvers. A variable so tests
// can point it at a temporary file.
var resolvConf = "/etc/resolv.conf"

// PublicResolvers are the DNS servers the client uses while the tunnel is up.
// The server does not relay queries to private networks, so the resolvers the
// machine had (often on a private address) cannot be used through the tunnel.
var PublicResolvers = []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("1.0.0.1")}

// Config is the client's network setup.
type Config struct {
	TunName  string       // the TUN interface
	Address  netip.Prefix // address assigned by the server, for example 10.66.0.2/32
	ServerIP netip.Addr   // the proxy's address, which must keep its direct route
	// DNS are the resolvers to use while the tunnel is up. They must be public
	// addresses: the server does not relay queries to private networks. Empty
	// leaves the system resolvers unchanged.
	DNS []netip.Addr
	// Direct are addresses that keep a route through the machine's own gateway,
	// not the tunnel. They are the servers of the excluded domains. The proxy's
	// address is always direct and need not be listed.
	Direct []netip.Addr
}

// Setup is an applied configuration. Undo reverses it.
type Setup struct {
	tun  string         // the TUN interface; its kernel state is gone once it is removed
	undo []func() error // reverses each change, last change first

	mu     sync.Mutex
	gw     netip.Addr // the gateway that reaches the proxy, if any
	dev    string     // the device that reaches the proxy
	server netip.Addr // the proxy's address
	direct map[netip.Addr]bool
	closed bool
}

// Network is what a connection needs from its network setup: the direct
// routes can change while the tunnel is up, and Undo restores everything.
type Network interface {
	SetDirect(addrs []netip.Addr) error
	Undo() error
}

// routeArgs returns the ip(8) arguments for a /32 route to addr through the
// given gateway and device. A zero gateway means the device is directly attached.
func routeArgs(verb string, addr, gw netip.Addr, dev string) []string {
	args := []string{"route", verb, addr.String() + "/32"}
	if gw.IsValid() {
		args = append(args, "via", gw.String())
	}
	return append(args, "dev", dev)
}

// Apply sets the address, brings the interface up, keeps a direct route to the
// proxy, sends the default IPv4 traffic into the TUN interface and points the
// system resolvers at c.DNS.
func Apply(c Config) (*Setup, error) {
	s := &Setup{tun: c.TunName}
	gw, dev, err := directRoute(c.ServerIP)
	if err != nil {
		return nil, err
	}
	steps := []struct {
		run  []string
		undo []string
	}{
		{[]string{"addr", "add", c.Address.String(), "dev", c.TunName},
			[]string{"addr", "del", c.Address.String(), "dev", c.TunName}},
		{[]string{"link", "set", "dev", c.TunName, "up"},
			[]string{"link", "set", "dev", c.TunName, "down"}},
	}
	s.gw, s.dev, s.server = gw, dev, c.ServerIP
	s.direct = map[netip.Addr]bool{}
	// Keep a direct route to the proxy so its own traffic does not enter the tunnel.
	steps = append(steps, struct{ run, undo []string }{
		routeArgs("add", c.ServerIP, gw, dev),
		routeArgs("del", c.ServerIP, gw, dev),
	})
	// Two halves of the IPv4 space cover the default route without replacing it.
	for _, half := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		steps = append(steps, struct{ run, undo []string }{
			[]string{"route", "add", half, "dev", c.TunName},
			[]string{"route", "del", half, "dev", c.TunName},
		})
	}
	// The tunnel adds headers to every packet, so 1500 bytes does not fit and large
	// TLS packets are silently dropped. 1280 passes (measured against the server).
	// The kernel also gives the TUN an IPv6 link-local address, whose packets the
	// server refuses, so IPv6 is turned off on this interface when possible.
	origMTU, err := os.ReadFile("/sys/class/net/" + c.TunName + "/mtu")
	if err != nil {
		return nil, fmt.Errorf("netcfg: %w", err)
	}
	steps = append(steps, struct{ run, undo []string }{
		[]string{"link", "set", "dev", c.TunName, "mtu", strconv.Itoa(TunnelMTU)},
		nil,
	})
	mtuUndo := func() error {
		if !deviceExists(c.TunName) {
			return nil // the TUN is gone once its file is closed; nothing to restore
		}
		err := ip("link", "set", "dev", c.TunName, "mtu", strings.TrimSpace(string(origMTU)))
		if err != nil && !deviceExists(c.TunName) {
			return nil // the interface was removed while restoring it
		}
		return err
	}
	for _, st := range steps {
		if err := ip(st.run...); err != nil {
			s.Undo()
			return nil, err
		}
		if st.undo == nil {
			continue
		}
		args := st.undo
		s.undo = append([]func() error{func() error { return ip(args...) }}, s.undo...)
	}
	if err := s.SetDirect(c.Direct); err != nil {
		s.Undo()
		return nil, err
	}
	s.undo = append([]func() error{mtuUndo}, s.undo...)
	// Best effort: containers mount /proc/sys read-only. The tunnel works without
	// it; the only cost is IPv6 link-local packets that the server drops.
	if writeSysctl(ipv6Path(c.TunName), "1") == nil {
		s.undo = append([]func() error{func() error {
			if !deviceExists(c.TunName) {
				return nil
			}
			err := writeSysctl(ipv6Path(c.TunName), "0")
			if err != nil && !deviceExists(c.TunName) {
				return nil
			}
			return err
		}}, s.undo...)
	}
	if len(c.DNS) > 0 {
		restore, err := setResolvers(resolvConf, c.DNS)
		if err != nil {
			s.Undo()
			return nil, err
		}
		s.undo = append([]func() error{restore}, s.undo...)
	}
	return s, nil
}

// Undo reverses the changes in the reverse order. It keeps going after an
// error and returns the first one.
//
// Once the TUN interface is removed, the kernel has already dropped its
// addresses and routes, so a failed change on it is not an error.
func (s *Setup) Undo() error {
	var first error
	s.mu.Lock()
	s.closed = true
	for a := range s.direct {
		if err := ip(routeArgs("del", a, s.gw, s.dev)...); err != nil && first == nil {
			first = err
		}
	}
	s.direct = nil
	s.mu.Unlock()
	for _, undo := range s.undo {
		if err := undo(); err != nil && first == nil {
			if s.tun != "" && !deviceExists(s.tun) {
				continue
			}
			first = err
		}
	}
	s.undo = nil
	return first
}

// SetDirect makes addrs the set of direct routes. New addresses get a route
// through the direct gateway and removed ones lose it. The proxy's own address
// and non-IPv4 addresses are skipped. It keeps going after an error and returns
// the first one.
func (s *Setup) SetDirect(addrs []netip.Addr) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("netcfg: setup already undone")
	}
	want := map[netip.Addr]bool{}
	for _, a := range addrs {
		a = a.Unmap()
		if a.Is4() && a != s.server {
			want[a] = true
		}
	}
	var first error
	for a := range s.direct {
		if want[a] {
			continue
		}
		if err := ip(routeArgs("del", a, s.gw, s.dev)...); err != nil && first == nil {
			first = err
		}
		delete(s.direct, a)
	}
	for a := range want {
		if s.direct[a] {
			continue
		}
		if err := ip(routeArgs("add", a, s.gw, s.dev)...); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		s.direct[a] = true
	}
	return first
}

// setResolvers writes a resolv.conf that uses servers and returns a function
// that puts the original back. A symlink (systemd-resolved's stub) is replaced
// by a regular file and restored as the same symlink.
func setResolvers(path string, servers []netip.Addr) (func() error, error) {
	var b strings.Builder
	b.WriteString("# written by doppler-vpn while the tunnel is up\n")
	for _, a := range servers {
		fmt.Fprintf(&b, "nameserver %s\n", a)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("netcfg: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return nil, fmt.Errorf("netcfg: %w", err)
		}
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("netcfg: %w", err)
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			os.Symlink(target, path)
			return nil, fmt.Errorf("netcfg: %w", err)
		}
		return func() error {
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("netcfg: %w", err)
			}
			return os.Symlink(target, path)
		}, nil
	}
	orig, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("netcfg: %w", err)
	}
	mode := info.Mode().Perm()
	// Write in place: the file may be a bind mount, which cannot be replaced.
	if err := os.WriteFile(path, []byte(b.String()), mode); err != nil {
		return nil, fmt.Errorf("netcfg: %w", err)
	}
	return func() error {
		if err := os.WriteFile(path, orig, mode); err != nil {
			return fmt.Errorf("netcfg: %w", err)
		}
		return nil
	}, nil
}

// directRoute returns the gateway and device that reach addr without the tunnel.
func directRoute(addr netip.Addr) (netip.Addr, string, error) {
	out, err := exec.Command("ip", "-4", "route", "get", addr.String()).Output()
	if err != nil {
		return netip.Addr{}, "", fmt.Errorf("netcfg: route to %s: %w", addr, err)
	}
	var gw netip.Addr
	dev := ""
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(line)
		for i := 0; i+1 < len(f); i++ {
			switch f[i] {
			case "via":
				gw, _ = netip.ParseAddr(f[i+1])
			case "dev":
				dev = f[i+1]
			}
		}
		if dev != "" {
			break
		}
	}
	if dev == "" {
		return netip.Addr{}, "", fmt.Errorf("netcfg: no device reaches %s", addr)
	}
	return gw, dev, nil
}

// deviceExists reports whether the network interface is still present.
func deviceExists(dev string) bool {
	_, err := os.Stat("/sys/class/net/" + dev)
	return err == nil
}

func ipv6Path(dev string) string {
	return "/proc/sys/net/ipv6/conf/" + dev + "/disable_ipv6"
}

// writeSysctl sets one kernel setting by writing its /proc file.
func writeSysctl(path, value string) error {
	if err := os.WriteFile(path, []byte(value+"\n"), 0o644); err != nil {
		return fmt.Errorf("netcfg: %w", err)
	}
	return nil
}

func ip(args ...string) error {
	out, err := exec.Command("ip", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("netcfg: ip %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
