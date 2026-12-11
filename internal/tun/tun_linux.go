//go:build linux

package tun

// Opens a Linux TUN device through /dev/net/tun. A TUN device carries raw IP
// packets without the packet information header; creating one needs
// CAP_NET_ADMIN.

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Open creates (or attaches to) the TUN device called name and returns it. The
// device carries IP packets without the 4-byte packet information header.
// The interface is not configured: its address and routes are set by the
// operator, for example with ip(8).
func Open(name string) (*os.File, error) {
	if name == "" || len(name) >= unix.IFNAMSIZ {
		return nil, fmt.Errorf("tun: invalid interface name %q", name)
	}
	// The descriptor is opened in blocking mode and wrapped with os.NewFile. Go's
	// poller cannot register /dev/net/tun (reads fail with "not pollable"), and
	// a blocking read works as the packet loops need.
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("tun: %w", err)
	}
	f := os.NewFile(uintptr(fd), "/dev/net/tun")
	var req struct {
		Name  [unix.IFNAMSIZ]byte
		Flags uint16
		_     [22]byte
	}
	copy(req.Name[:], name)
	req.Flags = unix.IFF_TUN | unix.IFF_NO_PI
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, f.Fd(), uintptr(unix.TUNSETIFF), uintptr(unsafe.Pointer(&req))); errno != 0 {
		f.Close()
		return nil, fmt.Errorf("tun: TUNSETIFF %s: %w", name, errno)
	}
	return f, nil
}
