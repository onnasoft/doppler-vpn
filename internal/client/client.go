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

// Package client runs a Doppler VPN session: it dials the CONNECT-IP proxy,
// receives its address and moves IP packets between the server and the TUN
// interface.
package client

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	connectip "github.com/quic-go/connect-ip-go"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	"github.com/yosida95/uritemplate/v3"
)

// Options are the settings of one session.
type Options struct {
	Template  string // CONNECT-IP URI, for example https://vpn.example.com:443/.well-known/masque/ip/
	Username  string
	Password  string
	TLSConfig *tls.Config   // nil uses the system roots
	Device    io.ReadWriter // the TUN device
}

// Session is an established CONNECT-IP session.
type Session struct {
	Conn    *connectip.Conn
	Address netip.Prefix // the address the server assigned, for example 10.66.0.2/32
	Server  netip.Addr   // the address the proxy was reached at, for routing
}

// Dial connects to the proxy and waits for the address it assigns.
func Dial(ctx context.Context, o Options) (*Session, error) {
	tmpl, err := uritemplate.New(normalizeTemplate(o.Template))
	if err != nil {
		return nil, fmt.Errorf("template: %w", err)
	}
	req, err := connectip.NewRequest(ctx, tmpl)
	if err != nil {
		return nil, err
	}
	if o.Username != "" {
		cred := base64.StdEncoding.EncodeToString([]byte(o.Username + ":" + o.Password))
		req.Header().Set("Proxy-Authorization", "Basic "+cred)
	}
	tlsConf := o.TLSConfig
	if tlsConf == nil {
		tlsConf = &tls.Config{}
	}
	tlsConf = tlsConf.Clone()
	tlsConf.NextProtos = []string{http3.NextProtoH3}

	tr := connectip.Transport{
		TLSClientConfig: tlsConf,
		// Keepalive pings stop QUIC's idle timeout (30s by default) from closing
		// the tunnel when the user is not sending traffic.
		QUICConfig: &quic.Config{
			EnableDatagrams:   true,
			InitialPacketSize: 1350,
			KeepAlivePeriod:   15 * time.Second,
		},
	}
	conn, rsp, err := tr.Dial(req)
	if err != nil {
		if rsp != nil && rsp.StatusCode == http.StatusProxyAuthRequired {
			return nil, errors.New("the proxy refused the credentials (407)")
		}
		return nil, fmt.Errorf("connect to the proxy: %w", err)
	}

	actx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	assigned, err := conn.ReceiveAddressAssignment(actx)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("address assignment: %w", err)
	}
	if len(assigned) == 0 {
		conn.Close()
		return nil, errors.New("the proxy assigned no address")
	}
	server, err := serverAddr(o.Template)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return &Session{Conn: conn, Address: assigned[0].IPPrefix, Server: server}, nil
}

// defaultPath is the CONNECT-IP path of the Doppler server.
const defaultPath = "/.well-known/masque/ip/"

// normalizeTemplate completes a server URL typed by the user. An https URL
// without a path gets the CONNECT-IP path, so https://vpn.example.com works.
// It also adds the default HTTPS port when there is none: the server checks
// the request's :authority against its own template, which always carries the
// port, so a URL without one would be rejected with 400.
func normalizeTemplate(template string) string {
	u, err := url.Parse(template)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return template
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = defaultPath
		u.RawPath = ""
	}
	if u.Port() == "" {
		u.Host = net.JoinHostPort(u.Hostname(), "443")
	}
	return u.String()
}

// serverAddr returns the IP the template's host resolves to, for the routing
// exception that keeps the tunnel's own traffic off the tunnel.
func serverAddr(template string) (netip.Addr, error) {
	u, err := url.Parse(template)
	if err != nil {
		return netip.Addr{}, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(context.Background(), "ip4", u.Hostname())
	if err != nil || len(ips) == 0 {
		return netip.Addr{}, fmt.Errorf("resolve %s: %v", u.Hostname(), err)
	}
	return ips[0], nil
}

// Run moves packets both ways until the session or the device fails, or ctx is done.
func Run(ctx context.Context, s *Session, dev io.ReadWriter) error {
	errc := make(chan error, 2)
	go func() {
		buf := make([]byte, 65535)
		for {
			n, err := dev.Read(buf)
			if err != nil {
				errc <- err
				return
			}
			// The tunnel carries IPv4 only. Packets of other versions are dropped
			// here, before they reach the server; Windows may send some into the
			// adapter until its IPv6 binding is off.
			if !isIPv4(buf[:n]) {
				continue
			}
			if _, err := s.Conn.WritePacket(buf[:n]); err != nil {
				continue
			}
		}
	}()
	go func() {
		buf := make([]byte, 65535)
		for {
			n, err := s.Conn.ReadPacket(buf)
			if err != nil {
				errc <- err
				return
			}
			if _, err := dev.Write(buf[:n]); err != nil {
				errc <- err
				return
			}
		}
	}()
	select {
	case err := <-errc:
		s.Conn.Close()
		return err
	case <-ctx.Done():
		s.Conn.Close()
		return ctx.Err()
	}
}

// isIPv4 reports whether pkt is an IPv4 packet: its first nibble is 4.
func isIPv4(pkt []byte) bool {
	return len(pkt) > 0 && pkt[0]>>4 == 4
}
