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

// Package tun opens TUN devices for the client: /dev/net/tun on Linux and the
// Wintun driver on Windows. A TUN device carries raw IP packets between the
// system and the program. The interface is not configured here; its address
// and routes are set by the netcfg package. This is a copy of the doppler
// module's internal/tun; the two must stay in step.
package tun
