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
