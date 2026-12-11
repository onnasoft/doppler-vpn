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

package ctl

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/onnasoft/doppler-vpn/internal/client"
	"github.com/onnasoft/doppler-vpn/internal/netcfg"
	"github.com/onnasoft/doppler-vpn/internal/session"
)

// startServer serves a manager whose dial always fails with the given error.
func startServer(t *testing.T, dialErr error) string {
	t.Helper()
	m := session.New(session.Deps{
		Dial: func(context.Context, client.Options) (*client.Session, error) {
			return nil, dialErr
		},
		OpenTUN: func(string) (io.ReadWriteCloser, error) { return nil, errors.New("unused") },
		Apply:   func(netcfg.Config) (netcfg.Network, error) { return nil, errors.New("unused") },
		Run:     func(context.Context, *client.Session, io.ReadWriter) error { return nil },
	})
	path := testSocket(t)
	l, err := Listen(path, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go NewServer(m, "doppler-vpn0").Serve(l)
	return path
}

// testSocket returns a control channel name unique to this test: a Unix socket
// in a temporary directory, or a named pipe on Windows.
func testSocket(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return `\\.\pipe\doppler-vpn-test-` + strings.ReplaceAll(t.Name(), "/", "-")
	}
	return filepath.Join(t.TempDir(), "c.sock")
}

func TestStatusWhenIdle(t *testing.T) {
	sock := startServer(t, nil)
	resp, err := Send(sock, Request{Cmd: "status"})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.OK || resp.Status.State != session.Disconnected {
		t.Fatalf("status = %+v", resp)
	}
}

func TestConnectNeedsAllFields(t *testing.T) {
	sock := startServer(t, nil)
	resp, err := Send(sock, Request{Cmd: "connect", URL: "https://x/", User: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.OK || !strings.Contains(resp.Error, "required") {
		t.Fatalf("connect without password = %+v", resp)
	}
}

// A refused connection reports the error, and the password is not in the reply.
func TestConnectFailureKeepsPasswordOut(t *testing.T) {
	sock := startServer(t, errors.New("the proxy refused the credentials (407)"))
	secret := "Sup3r-Secret!"
	resp, err := Send(sock, Request{Cmd: "connect", URL: "https://x/", User: "alice", Password: secret})
	if err != nil {
		t.Fatal(err)
	}
	if resp.OK || !strings.Contains(resp.Error, "407") {
		t.Fatalf("connect = %+v", resp)
	}
	raw, _ := Send(sock, Request{Cmd: "status"})
	if strings.Contains(resp.Error, secret) || strings.Contains(raw.Status.Error, secret) {
		t.Fatal("password appeared in a response")
	}
}

func TestUnknownCommand(t *testing.T) {
	sock := startServer(t, nil)
	resp, _ := Send(sock, Request{Cmd: "reboot"})
	if resp.OK || !strings.Contains(resp.Error, "unknown") {
		t.Fatalf("response = %+v", resp)
	}
}
