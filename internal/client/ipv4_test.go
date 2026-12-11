package client

import "testing"

func TestIsIPv4(t *testing.T) {
	cases := []struct {
		name string
		pkt  []byte
		want bool
	}{
		{"ipv4", []byte{0x45, 0, 0, 20}, true},
		{"ipv6", []byte{0x60, 0, 0, 0}, false},
		{"empty", nil, false},
	}
	for _, c := range cases {
		if got := isIPv4(c.pkt); got != c.want {
			t.Errorf("%s: isIPv4 = %v, want %v", c.name, got, c.want)
		}
	}
}
