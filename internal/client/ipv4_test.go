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
