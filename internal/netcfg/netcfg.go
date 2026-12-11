// Package netcfg sets the address and routes of the client's TUN interface with
// ip(8). It needs CAP_NET_ADMIN. Every change it makes is listed so Undo can
// reverse it.
package netcfg

import (
	"fmt"
	"net/netip"
	"os/exec"
	"strings"
)

// Config is the client's network setup.
type Config struct {
	TunName  string       // the TUN interface
	Address  netip.Prefix // address assigned by the server, for example 10.66.0.2/32
	ServerIP netip.Addr   // the proxy's address, which must keep its direct route
}

// Setup is an applied configuration. Undo reverses it.
type Setup struct {
	undo [][]string // ip(8) arguments that reverse each change, last change first
}

// Apply sets the address, brings the interface up, keeps a direct route to the
// proxy and sends the default IPv4 traffic into the TUN interface.
func Apply(c Config) (*Setup, error) {
	s := &Setup{}
	gw, dev, err := directRoute(c.ServerIP)
	if err != nil {
		return nil, err
	}
	steps := []struct {
		run, undo []string
	}{
		{[]string{"addr", "add", c.Address.String(), "dev", c.TunName},
			[]string{"addr", "del", c.Address.String(), "dev", c.TunName}},
		{[]string{"link", "set", "dev", c.TunName, "up"},
			[]string{"link", "set", "dev", c.TunName, "down"}},
	}
	// Keep a direct route to the proxy so its own traffic does not enter the tunnel.
	bypass := []string{"route", "add", c.ServerIP.String() + "/32"}
	if gw.IsValid() {
		bypass = append(bypass, "via", gw.String())
	}
	bypass = append(bypass, "dev", dev)
	steps = append(steps, struct{ run, undo []string }{
		bypass,
		[]string{"route", "del", c.ServerIP.String() + "/32"},
	})
	// Two halves of the IPv4 space cover the default route without replacing it.
	for _, half := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		steps = append(steps, struct{ run, undo []string }{
			[]string{"route", "add", half, "dev", c.TunName},
			[]string{"route", "del", half, "dev", c.TunName},
		})
	}
	for _, st := range steps {
		if err := ip(st.run...); err != nil {
			s.Undo()
			return nil, err
		}
		s.undo = append([][]string{st.undo}, s.undo...)
	}
	return s, nil
}

// Undo reverses the changes in the reverse order. It keeps going after an
// error and returns the first one.
func (s *Setup) Undo() error {
	var first error
	for _, args := range s.undo {
		if err := ip(args...); err != nil && first == nil {
			first = err
		}
	}
	s.undo = nil
	return first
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

func ip(args ...string) error {
	out, err := exec.Command("ip", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("netcfg: ip %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
