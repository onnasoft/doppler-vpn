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
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// echo starts a TCP server that writes back what it reads.
func echo(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	return l.Addr().String()
}

// fakeServer is the Doppler CONNECT endpoint: TLS, HTTP/1.1, Basic auth.
func fakeServer(t *testing.T, user, pass string) (addr string, roots *x509.CertPool) {
	t.Helper()
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Proxy-Authorization") != want {
			w.Header().Set("Proxy-Authenticate", `Basic realm="Doppler"`)
			http.Error(w, "auth", http.StatusProxyAuthRequired)
			return
		}
		dst, err := net.DialTimeout("tcp", r.Host, 5*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			dst.Close()
			return
		}
		io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { io.Copy(dst, buf); dst.Close() }()
		io.Copy(conn, dst)
		conn.Close()
	}))
	ts.StartTLS()
	t.Cleanup(ts.Close)
	pool := x509.NewCertPool()
	pool.AddCert(ts.Certificate())
	return ts.Listener.Addr().String(), pool
}

// local starts Serve on a loopback port and returns its address.
func local(t *testing.T, u Upstream) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go Serve(ctx, l, u)
	return l.Addr().String()
}

func connectVia(t *testing.T, proxy, target string) (net.Conn, *bufio.Reader, *http.Response) {
	t.Helper()
	c, err := net.Dial("tcp", proxy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n")
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatal(err)
	}
	return c, br, resp
}

func TestTunnelRelaysBothWays(t *testing.T) {
	addr, roots := fakeServer(t, "vpn", "secret")
	target := echo(t)
	proxy := local(t, Upstream{Addr: addr, User: "vpn", Password: "secret", TLSConfig: &tls.Config{RootCAs: roots}})

	c, br, resp := connectVia(t, proxy, target)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %s", resp.Status)
	}
	io.WriteString(c, "hello")
	buf := make([]byte, 5)
	if _, err := io.ReadFull(br, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("echo = %q, %v", buf, err)
	}
}

func TestBytesSentWithTheConnectArrive(t *testing.T) {
	addr, roots := fakeServer(t, "vpn", "secret")
	target := echo(t)
	proxy := local(t, Upstream{Addr: addr, User: "vpn", Password: "secret", TLSConfig: &tls.Config{RootCAs: roots}})

	c, err := net.Dial("tcp", proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// The payload goes in the same write as the CONNECT, before any response.
	io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\nearly")
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("response %v, %v", resp, err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(br, buf); err != nil || string(buf) != "early" {
		t.Fatalf("echo = %q, %v", buf, err)
	}
}

func TestWrongPasswordIsBadGateway(t *testing.T) {
	addr, roots := fakeServer(t, "vpn", "secret")
	proxy := local(t, Upstream{Addr: addr, User: "vpn", Password: "wrong", TLSConfig: &tls.Config{RootCAs: roots}})

	_, _, resp := connectVia(t, proxy, "example.com:443")
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %s, want 502", resp.Status)
	}
}

func TestOnlyConnectIsAccepted(t *testing.T) {
	addr, roots := fakeServer(t, "vpn", "secret")
	proxy := local(t, Upstream{Addr: addr, User: "vpn", Password: "secret", TLSConfig: &tls.Config{RootCAs: roots}})

	c, err := net.Dial("tcp", proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	io.WriteString(c, "GET http://example.com/ HTTP/1.1\r\nHost: example.com\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status %s, want 405", resp.Status)
	}
	if !strings.Contains(resp.Status, "Method Not Allowed") {
		t.Fatalf("status line %q", resp.Status)
	}
}

func TestNameIsResolvedHereBeforeConnect(t *testing.T) {
	addr, roots := fakeServer(t, "vpn", "secret")
	target := echo(t)
	_, port, _ := net.SplitHostPort(target)
	// The fake server dials whatever address it is given. The name must reach it as an IP.
	proxy := local(t, Upstream{Addr: addr, User: "vpn", Password: "secret", TLSConfig: &tls.Config{RootCAs: roots}})

	c, br, resp := connectVia(t, proxy, "localhost:"+port)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %s", resp.Status)
	}
	io.WriteString(c, "name")
	buf := make([]byte, 4)
	if _, err := io.ReadFull(br, buf); err != nil || string(buf) != "name" {
		t.Fatalf("echo = %q, %v", buf, err)
	}
}

func TestUnresolvableNameIsBadGateway(t *testing.T) {
	addr, roots := fakeServer(t, "vpn", "secret")
	proxy := local(t, Upstream{Addr: addr, User: "vpn", Password: "secret", TLSConfig: &tls.Config{RootCAs: roots}})

	_, _, resp := connectVia(t, proxy, "no-such-host.invalid:443")
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %s, want 502", resp.Status)
	}
}
