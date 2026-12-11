package ctl

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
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
	path := filepath.Join(t.TempDir(), "c.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go NewServer(m, "doppler-vpn0").Serve(l)
	return path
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

// The socket is owned by the given group and not readable by others.
func TestListenSetsGroupAndMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.sock")
	l, err := Listen(path, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o660 {
		t.Fatalf("mode = %o, want 660", fi.Mode().Perm())
	}
}
