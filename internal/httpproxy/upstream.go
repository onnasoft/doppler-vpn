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

// Package httpproxy carries TCP connections through the Doppler server's HTTP
// CONNECT proxy. Each connection is an independent request with its own
// credentials, so any server instance can handle it.
package httpproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// Upstream is the Doppler server's HTTP CONNECT endpoint. The connection to it
// is always TLS, because the server accepts credentials only over TLS.
type Upstream struct {
	Addr        string // host:port, for example vpn.example.com:443
	User        string
	Password    string
	TLSConfig   *tls.Config // nil uses the system roots; ServerName is set from Addr
	DialTimeout time.Duration
}

// ErrRefused is returned when the server answers the CONNECT with a status other
// than 200, for example 407 for wrong credentials.
var ErrRefused = errors.New("httpproxy: upstream refused the CONNECT")

// Connect opens a tunnel to target (host:port) through the server.
func (u Upstream) Connect(ctx context.Context, target string) (net.Conn, error) {
	timeout := u.DialTimeout
	if timeout == 0 {
		timeout = 15 * time.Second
	}
	host, _, err := net.SplitHostPort(u.Addr)
	if err != nil {
		return nil, fmt.Errorf("httpproxy: server address: %w", err)
	}
	conf := u.TLSConfig.Clone()
	if conf == nil {
		conf = &tls.Config{}
	}
	if conf.ServerName == "" {
		conf.ServerName = host
	}
	// HTTP/1.1 only: the CONNECT is written and read as plain text.
	conf.NextProtos = []string{"http/1.1"}

	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: timeout}, Config: conf}
	conn, err := d.DialContext(ctx, "tcp", u.Addr)
	if err != nil {
		return nil, fmt.Errorf("httpproxy: dial %s: %w", u.Addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	} else {
		conn.SetDeadline(time.Now().Add(timeout))
	}

	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Host: target},
		Host:   target,
		Header: http.Header{},
	}
	if u.User != "" {
		token := base64.StdEncoding.EncodeToString([]byte(u.User + ":" + u.Password))
		req.Header.Set("Proxy-Authorization", "Basic "+token)
	}
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("httpproxy: write CONNECT: %w", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("httpproxy: read CONNECT response: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, fmt.Errorf("%w: %s", ErrRefused, resp.Status)
	}
	conn.SetDeadline(time.Time{})
	return &bufferedConn{Conn: conn, r: br}, nil
}

// bufferedConn returns bytes the server sent after the CONNECT response before
// the caller reads from the connection.
type bufferedConn struct {
	net.Conn
	r io.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// CloseWrite passes the half-close on to the TLS connection when it has one.
func (c *bufferedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Conn.Close()
}
