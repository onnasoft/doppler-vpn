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

package session

import (
	"context"
	"io"

	"github.com/onnasoft/doppler-vpn/internal/client"
	"github.com/onnasoft/doppler-vpn/internal/netcfg"
	"github.com/onnasoft/doppler-vpn/internal/tun"
)

// SystemDeps returns the real operations: the TUN device, the network settings of
// the platform (ip(8) on Linux, netsh and route on Windows) and the CONNECT-IP client.
func SystemDeps() Deps {
	return Deps{
		Dial: client.Dial,
		OpenTUN: func(name string) (io.ReadWriteCloser, error) {
			f, err := tun.Open(name)
			if err != nil {
				return nil, err
			}
			return f, nil
		},
		Apply: func(c netcfg.Config) (netcfg.Network, error) {
			s, err := netcfg.Apply(c)
			if err != nil {
				return nil, err
			}
			return s, nil
		},
		Run: func(ctx context.Context, s *client.Session, dev io.ReadWriter) error {
			return client.Run(ctx, s, dev)
		},
	}
}
