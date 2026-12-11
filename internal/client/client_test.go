package client

import "testing"

func TestWithPort(t *testing.T) {
	cases := map[string]string{
		// No port: the default HTTPS port is added, the path is kept.
		"https://vpn.onnasoft.us/.well-known/masque/ip/":   "https://vpn.onnasoft.us:443/.well-known/masque/ip/",
		"https://vpn.example.com/.well-known/masque/ip/?x": "https://vpn.example.com:443/.well-known/masque/ip/?x",
		// IPv6 literal without a port.
		"https://[2001:db8::1]/.well-known/masque/ip/": "https://[2001:db8::1]:443/.well-known/masque/ip/",
		// An explicit port is left alone.
		"https://vpn.example.com:8443/.well-known/masque/ip/": "https://vpn.example.com:8443/.well-known/masque/ip/",
		// Not https: left alone.
		"http://vpn.example.com/x": "http://vpn.example.com/x",
	}
	for in, want := range cases {
		if got := withPort(in); got != want {
			t.Errorf("withPort(%q) = %q, want %q", in, got, want)
		}
	}
}
