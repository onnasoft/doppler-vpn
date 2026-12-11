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

// Package session owns one VPN connection: it dials the server, configures the
// network, moves packets, and undoes the configuration when it ends. The
// daemon and the CLI use it; it keeps no password after Connect returns.
package session

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net/netip"
	"os"
	"sync"
	"time"

	"github.com/onnasoft/doppler-vpn/internal/client"
	"github.com/onnasoft/doppler-vpn/internal/domains"
	"github.com/onnasoft/doppler-vpn/internal/netcfg"
)

// directRefresh is how often the excluded names are resolved again, since the
// addresses behind a name can change.
const directRefresh = 5 * time.Minute

// State is the connection state reported to the user.
type State string

const (
	Disconnected  State = "disconnected"
	Connecting    State = "connecting"
	Connected     State = "connected"
	Disconnecting State = "disconnecting"
)

// Status is a snapshot of the connection.
type Status struct {
	State   State  `json:"state"`
	Address string `json:"address,omitempty"`
	Server  string `json:"server,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Params are the user's settings for one connection.
type Params struct {
	URL      string // CONNECT-IP URI
	User     string
	Password string
	TUN      string // TUN interface name
	CAFile   string // optional extra certificate authority
	// Exclude are host names that go directly, not through the tunnel.
	Exclude []string
}

// Deps are the operations a session uses. Tests replace them.
type Deps struct {
	Dial    func(ctx context.Context, o client.Options) (*client.Session, error)
	OpenTUN func(name string) (io.ReadWriteCloser, error)
	Apply   func(c netcfg.Config) (netcfg.Network, error)
	Run     func(ctx context.Context, s *client.Session, dev io.ReadWriter) error
	// Lookup returns the IPv4 addresses of one host name. Nil means the system resolver.
	Lookup func(ctx context.Context, name string) ([]netip.Addr, error)
}

func (m *Manager) lookup(ctx context.Context, name string) ([]netip.Addr, error) {
	if m.deps.Lookup != nil {
		return m.deps.Lookup(ctx, name)
	}
	return domains.Lookup(ctx, name)
}

// resolveAll resolves each excluded name. A name that fails keeps the addresses
// it had in prev, so a DNS failure does not drop its direct route.
func (m *Manager) resolveAll(ctx context.Context, names []string, prev map[string][]netip.Addr) map[string][]netip.Addr {
	out := map[string][]netip.Addr{}
	for _, n := range names {
		addrs, err := m.lookup(ctx, n)
		if err != nil {
			log.Printf("excluded domain %s: %v", n, err)
			if old, ok := prev[n]; ok {
				out[n] = old
			}
			continue
		}
		out[n] = addrs
	}
	return out
}

func union(byName map[string][]netip.Addr) []netip.Addr {
	seen := map[netip.Addr]bool{}
	var out []netip.Addr
	for _, addrs := range byName {
		for _, a := range addrs {
			if !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
	}
	return out
}

// refreshDirect resolves the excluded names every directRefresh until ctx ends,
// and updates the direct routes to the addresses they have now.
func (m *Manager) refreshDirect(ctx context.Context, n netcfg.Network, names []string, byName map[string][]netip.Addr) {
	t := time.NewTicker(directRefresh)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		byName = m.resolveAll(rctx, names, byName)
		cancel()
		if err := n.SetDirect(union(byName)); err != nil {
			log.Printf("excluded domains: %v", err)
		}
	}
}

// ErrBusy is returned by Connect while a connection is active or starting.
var ErrBusy = errors.New("already connected or connecting")

// Manager runs at most one connection at a time.
type Manager struct {
	deps Deps

	mu     sync.Mutex
	status Status
	cancel context.CancelFunc
	done   chan struct{} // closed when the active connection is fully torn down
}

// New returns a manager that uses deps.
func New(deps Deps) *Manager {
	return &Manager{deps: deps, status: Status{State: Disconnected}}
}

// Status returns the current state.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

// Connect dials the server and configures the network. It returns when the
// connection is up, or with the error that stopped it. The connection then runs
// in the background until Disconnect or a failure.
func (m *Manager) Connect(ctx context.Context, p Params) error {
	m.mu.Lock()
	if m.status.State != Disconnected {
		m.mu.Unlock()
		return ErrBusy
	}
	m.status = Status{State: Connecting}
	m.mu.Unlock()

	fail := func(err error) error {
		m.mu.Lock()
		m.status = Status{State: Disconnected, Error: err.Error()}
		m.mu.Unlock()
		return err
	}

	tlsConf, err := tlsFor(p.CAFile)
	if err != nil {
		return fail(err)
	}
	s, err := m.deps.Dial(ctx, client.Options{
		Template:  p.URL,
		Username:  p.User,
		Password:  p.Password,
		TLSConfig: tlsConf,
	})
	if err != nil {
		return fail(err)
	}
	dev, err := m.deps.OpenTUN(p.TUN)
	if err != nil {
		s.Conn.Close()
		return fail(err)
	}
	// The excluded names are resolved before the tunnel is up, so their addresses
	// are the ones this machine's own resolver gives.
	byName := m.resolveAll(ctx, p.Exclude, nil)
	var direct []netip.Addr
	if len(p.Exclude) > 0 {
		direct = union(byName)
	}
	setup, err := m.deps.Apply(netcfg.Config{TunName: p.TUN, Address: s.Address, ServerIP: s.Server, DNS: netcfg.PublicResolvers, Direct: direct})
	if err != nil {
		s.Conn.Close()
		dev.Close()
		return fail(err)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.mu.Lock()
	m.cancel = cancel
	m.done = done
	m.status = Status{State: Connected, Address: s.Address.String(), Server: s.Server.String()}
	m.mu.Unlock()

	if len(p.Exclude) > 0 {
		go m.refreshDirect(runCtx, setup, p.Exclude, byName)
	}

	go func() {
		defer close(done)
		err := m.deps.Run(runCtx, s, dev)
		dev.Close()
		undoErr := setup.Undo()
		m.mu.Lock()
		defer m.mu.Unlock()
		m.cancel = nil
		m.status = Status{State: Disconnected}
		if runCtx.Err() == nil && err != nil {
			m.status.Error = err.Error()
		} else if undoErr != nil {
			m.status.Error = undoErr.Error()
		}
	}()
	return nil
}

// Disconnect ends the connection and waits until the network is restored.
func (m *Manager) Disconnect() error {
	m.mu.Lock()
	cancel, done := m.cancel, m.done
	if m.status.State != Connected {
		m.mu.Unlock()
		return nil
	}
	m.status.State = Disconnecting
	m.mu.Unlock()
	cancel()
	<-done
	return nil
}

// tlsFor returns the TLS settings for the proxy. An empty caFile means the system roots.
func tlsFor(caFile string) (*tls.Config, error) {
	conf := &tls.Config{}
	if caFile == "" {
		return conf, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("no certificate found in " + caFile)
	}
	conf.RootCAs = pool
	return conf, nil
}
