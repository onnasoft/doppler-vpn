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

// Package netcfg sets the address, routes and DNS resolvers of the client while
// the tunnel is up: ip(8) and /etc/resolv.conf on Linux, netsh and route on
// Windows. Every change it makes is recorded so Undo can reverse it.
package netcfg

import (
	"fmt"
	"net/netip"
	"sync"
)

// TunnelMTU is the MTU of the TUN interface while the tunnel is up.
const TunnelMTU = 1280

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
		if err := routeDel(a, s.gw, s.dev); err != nil && first == nil {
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
		if err := routeDel(a, s.gw, s.dev); err != nil && first == nil {
			first = err
		}
		delete(s.direct, a)
	}
	for a := range want {
		if s.direct[a] {
			continue
		}
		if err := routeAdd(a, s.gw, s.dev); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		s.direct[a] = true
	}
	return first
}
