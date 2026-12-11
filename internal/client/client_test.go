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

package client

import "testing"

func TestNormalizeTemplate(t *testing.T) {
	cases := map[string]string{
		// No port: the default HTTPS port is added, the path is kept.
		"https://vpn.onnasoft.us/.well-known/masque/ip/":   "https://vpn.onnasoft.us:443/.well-known/masque/ip/",
		"https://vpn.example.com/.well-known/masque/ip/?x": "https://vpn.example.com:443/.well-known/masque/ip/?x",
		// IPv6 literal without a port.
		"https://[2001:db8::1]/.well-known/masque/ip/": "https://[2001:db8::1]:443/.well-known/masque/ip/",
		// An explicit port is left alone.
		"https://vpn.example.com:8443/.well-known/masque/ip/": "https://vpn.example.com:8443/.well-known/masque/ip/",
		// Only the host: the CONNECT-IP path is added, with or without a slash.
		"https://vpn.onnasoft.us":      "https://vpn.onnasoft.us:443/.well-known/masque/ip/",
		"https://vpn.onnasoft.us/":     "https://vpn.onnasoft.us:443/.well-known/masque/ip/",
		"https://vpn.example.com:8443": "https://vpn.example.com:8443/.well-known/masque/ip/",
		// A path that is set is kept as typed.
		"https://vpn.example.com/custom/ip/": "https://vpn.example.com:443/custom/ip/",
		// Not https: left alone.
		"http://vpn.example.com/x": "http://vpn.example.com/x",
	}
	for in, want := range cases {
		if got := normalizeTemplate(in); got != want {
			t.Errorf("normalizeTemplate(%q) = %q, want %q", in, got, want)
		}
	}
}
