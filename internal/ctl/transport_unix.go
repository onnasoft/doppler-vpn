//go:build !windows

package ctl

import (
	"fmt"
	"net"
	"os"
	"time"
)

// DefaultSocket is where doppler-vpnd listens unless told otherwise.
const DefaultSocket = "/run/doppler-vpn/control.sock"

func dial(path string) (net.Conn, error) {
	return net.DialTimeout("unix", path, 5*time.Second)
}

// Listen creates the control socket. The file is owned by group and readable
// and writable by that group only.
func Listen(path string, group int) (net.Listener, error) {
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chown(path, -1, group); err != nil {
		l.Close()
		return nil, fmt.Errorf("socket group: %w", err)
	}
	if err := os.Chmod(path, 0o660); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}
