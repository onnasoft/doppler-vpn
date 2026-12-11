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
