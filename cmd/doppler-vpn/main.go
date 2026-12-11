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

// Command doppler-vpn is the Linux client of the Doppler VPN. It connects to a
// Doppler server over CONNECT-IP (RFC 9484) on HTTP/3, configures a TUN
// interface and sends the machine's IPv4 traffic through the server.
//
// It needs CAP_NET_ADMIN (run as root, or grant the capability). Ctrl-C or
// SIGTERM restores the network configuration.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/onnasoft/doppler-vpn/internal/client"
	"github.com/onnasoft/doppler-vpn/internal/netcfg"
	"github.com/onnasoft/doppler-vpn/internal/tun"
)

func main() {
	server := flag.String("server", "", "CONNECT-IP URI, for example https://vpn.example.com:443/.well-known/masque/ip/")
	user := flag.String("user", "", "user name")
	ca := flag.String("ca", "", "PEM certificate to trust in addition to the system roots (optional)")
	name := flag.String("tun", "doppler-vpn0", "TUN interface name")
	flag.Parse()

	if *server == "" {
		fmt.Fprintln(os.Stderr, "doppler-vpn: -server is required")
		os.Exit(2)
	}
	// The password is read from the environment so it does not show in ps.
	password := os.Getenv("DOPPLER_VPN_PASSWORD")

	tlsConf := &tls.Config{}
	if *ca != "" {
		pem, err := os.ReadFile(*ca)
		if err != nil {
			log.Fatal(err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			log.Fatal("-ca: no certificate found in " + *ca)
		}
		tlsConf.RootCAs = pool
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dev, err := tun.Open(*name)
	if err != nil {
		log.Fatal(err)
	}
	defer dev.Close()

	s, err := client.Dial(ctx, client.Options{
		Template:  *server,
		Username:  *user,
		Password:  password,
		TLSConfig: tlsConf,
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("connected: address %s", s.Address)

	setup, err := netcfg.Apply(netcfg.Config{TunName: *name, Address: s.Address, ServerIP: s.Server, DNS: netcfg.PublicResolvers})
	if err != nil {
		s.Conn.Close()
		log.Fatal(err)
	}
	defer func() {
		if err := setup.Undo(); err != nil {
			log.Printf("restoring network configuration: %v", err)
		}
	}()

	if err := client.Run(ctx, s, dev); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
	log.Print("disconnected")
}
