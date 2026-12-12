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
package httpproxy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
)

// Serve accepts local HTTP proxy connections on l and sends each CONNECT
// through u. It returns when l is closed or ctx is done. Only CONNECT is
// supported: plain HTTP requests get 405, so the proxy is for HTTPS and for
// any TCP protocol an application tunnels with CONNECT.
func Serve(ctx context.Context, l net.Listener, u Upstream) error {
	go func() {
		<-ctx.Done()
		l.Close()
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go handle(ctx, c, u)
	}
}

func handle(ctx context.Context, c net.Conn, u Upstream) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if req.Method != http.MethodConnect {
		writeStatus(c, http.StatusMethodNotAllowed, "only CONNECT is supported")
		return
	}
	target := req.Host
	if target == "" {
		writeStatus(c, http.StatusBadRequest, "CONNECT needs a host:port")
		return
	}
	// The server decides on addresses, as the VPN does for every packet. A name is
	// resolved here, so the server never has to resolve it (its own resolution
	// can deny names that the same address would pass).
	ip, err := resolveTarget(ctx, target)
	if err != nil {
		writeStatus(c, http.StatusBadGateway, err.Error())
		return
	}
	up, err := u.Connect(ctx, ip)
	if err != nil {
		log.Printf("CONNECT %s: %v", target, err)
		if errors.Is(err, ErrRefused) {
			writeStatus(c, http.StatusBadGateway, err.Error())
		} else {
			writeStatus(c, http.StatusBadGateway, "cannot reach the Doppler server")
		}
		return
	}
	defer up.Close()
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	relay(c, br, up)
}

// relay copies both ways until one side closes. br holds bytes the application
// sent right after its CONNECT request, so they are forwarded first.
func relay(client net.Conn, br *bufio.Reader, up net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		io.Copy(up, br)
		closeWrite(up)
	}()
	go func() {
		defer wg.Done()
		io.Copy(client, up)
		closeWrite(client)
	}()
	wg.Wait()
}

// closeWrite signals end of stream to the peer when the connection allows it.
func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		cw.CloseWrite()
		return
	}
	c.Close()
}

func writeStatus(c net.Conn, code int, msg string) {
	fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Type: text/plain\r\nConnection: close\r\n\r\n%s\n", code, http.StatusText(code), msg)
}

// resolveTarget returns host:port with an IPv4 address in place of the name. The
// VPN is IPv4 only, so the proxy is too. An address literal is returned as is.
func resolveTarget(ctx context.Context, hostport string) (string, error) {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return "", fmt.Errorf("CONNECT target %q: %w", hostport, err)
	}
	if net.ParseIP(host) != nil {
		return hostport, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return "", fmt.Errorf("cannot resolve %s: %w", host, err)
	}
	for _, a := range addrs {
		if ip4 := a.IP.To4(); ip4 != nil {
			return net.JoinHostPort(ip4.String(), port), nil
		}
	}
	return "", fmt.Errorf("no IPv4 address for %s", host)
}
