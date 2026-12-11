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

//go:build windows

package tun

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Wintun is the driver that provides the TUN device on Windows. wintun.dll is
// loaded from the directory of the program, so it ships next to the .exe.
// https://www.wintun.net

const (
	ringCapacity      = 0x400000 // bytes of packet ring per direction; a power of two
	errNoMoreItems    = syscall.Errno(259)
	errBufferOverflow = syscall.Errno(111)
)

var (
	dllOnce sync.Once
	dll     *windows.LazyDLL
	dllErr  error
)

func loadDLL() (*windows.LazyDLL, error) {
	dllOnce.Do(func() {
		path := "wintun.dll"
		if exe, err := os.Executable(); err == nil {
			path = filepath.Join(filepath.Dir(exe), "wintun.dll")
		}
		dll = windows.NewLazyDLL(path)
		dllErr = dll.Load()
		if dllErr != nil {
			dllErr = fmt.Errorf("tun: load %s: %w", path, dllErr)
		}
	})
	return dll, dllErr
}

func proc(name string) (*windows.LazyProc, error) {
	d, err := loadDLL()
	if err != nil {
		return nil, err
	}
	return d.NewProc(name), nil
}

// call runs a Wintun function that returns one handle or pointer.
func call(name string, args ...uintptr) (uintptr, error) {
	p, err := proc(name)
	if err != nil {
		return 0, err
	}
	r, _, err := p.Call(args...)
	return r, err
}

// ringBytes views n bytes at addr, a packet buffer that the driver owns until
// it is sent or released. The address comes from a Wintun call, so the pointer
// is converted here, the one place that does it.
func ringBytes(addr uintptr, n int) []byte {
	ptr := *(*unsafe.Pointer)(unsafe.Pointer(&addr))
	return unsafe.Slice((*byte)(ptr), n)
}

// Device is an open Wintun adapter with a running packet session. Read and
// Write carry one IP packet per call.
type Device struct {
	adapter uintptr
	session uintptr
	event   windows.Handle // signalled when a packet can be read

	mu     sync.RWMutex // Close takes the write lock: no call runs after the session ends
	closed bool
}

// Open creates the Wintun adapter called name (or attaches to it if it exists)
// and starts a packet session. It needs administrator rights.
func Open(name string) (*Device, error) {
	if name == "" {
		return nil, errors.New("tun: empty interface name")
	}
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, fmt.Errorf("tun: %w", err)
	}
	adapter, _ := call("WintunOpenAdapter", uintptr(unsafe.Pointer(n)))
	if adapter == 0 {
		kind, err := windows.UTF16PtrFromString("doppler")
		if err != nil {
			return nil, fmt.Errorf("tun: %w", err)
		}
		adapter, err = call("WintunCreateAdapter", uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(kind)), 0)
		if adapter == 0 {
			return nil, fmt.Errorf("tun: create adapter %s: %w", name, err)
		}
	}
	session, err := call("WintunStartSession", adapter, ringCapacity)
	if session == 0 {
		call("WintunCloseAdapter", adapter)
		return nil, fmt.Errorf("tun: start session on %s: %w", name, err)
	}
	event, _ := call("WintunGetReadWaitEvent", session)
	return &Device{adapter: adapter, session: session, event: windows.Handle(event)}, nil
}

// Read returns the next IP packet. It waits until a packet arrives or the
// device is closed.
func (d *Device) Read(p []byte) (int, error) {
	for {
		d.mu.RLock()
		if d.closed {
			d.mu.RUnlock()
			return 0, os.ErrClosed
		}
		var size uint32
		pkt, err := call("WintunReceivePacket", d.session, uintptr(unsafe.Pointer(&size)))
		if pkt != 0 {
			if int(size) > len(p) {
				call("WintunReleaseReceivePacket", d.session, pkt)
				d.mu.RUnlock()
				return 0, fmt.Errorf("tun: packet of %d bytes does not fit in %d", size, len(p))
			}
			n := copy(p, ringBytes(pkt, int(size)))
			call("WintunReleaseReceivePacket", d.session, pkt)
			d.mu.RUnlock()
			return n, nil
		}
		d.mu.RUnlock()
		if !errors.Is(err, errNoMoreItems) {
			return 0, fmt.Errorf("tun: receive: %w", err)
		}
		// Wait for the driver's signal, with a timeout so Close is noticed.
		windows.WaitForSingleObject(d.event, 500)
	}
}

// Write sends one IP packet. When the driver's ring is full the packet is
// dropped, as a full queue would drop it.
func (d *Device) Write(p []byte) (int, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return 0, os.ErrClosed
	}
	pkt, err := call("WintunAllocateSendPacket", d.session, uintptr(len(p)))
	if pkt == 0 {
		if errors.Is(err, errBufferOverflow) {
			return len(p), nil
		}
		return 0, fmt.Errorf("tun: allocate %d bytes: %w", len(p), err)
	}
	copy(ringBytes(pkt, len(p)), p)
	call("WintunSendPacket", d.session, pkt)
	return len(p), nil
}

// Close ends the session and removes the adapter.
func (d *Device) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	call("WintunEndSession", d.session)
	call("WintunCloseAdapter", d.adapter)
	return nil
}
