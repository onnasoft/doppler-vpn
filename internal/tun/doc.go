// Package tun opens TUN devices for the client: /dev/net/tun on Linux and the
// Wintun driver on Windows. A TUN device carries raw IP packets between the
// system and the program. The interface is not configured here; its address
// and routes are set by the netcfg package. This is a copy of the doppler
// module's internal/tun; the two must stay in step.
package tun
