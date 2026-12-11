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

package ctl

import (
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DefaultSocket is the named pipe doppler-vpnd listens on.
const DefaultSocket = `\\.\pipe\doppler-vpn`

// pipeSDDL gives full access to SYSTEM and Administrators, and read and write
// access to interactive users (the people signed in at the console), which is
// what the GUI runs as. Other accounts cannot connect.
const pipeSDDL = "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGW;;;IU)"

// pipeConn is one end of a named pipe. It implements net.Conn; deadlines are
// not supported on blocking pipe handles, so they are ignored. The server side
// flushes and disconnects the client on close so the response is delivered.
type pipeConn struct {
	f      *os.File
	server bool
}

func (c *pipeConn) Read(p []byte) (int, error)  { return c.f.Read(p) }
func (c *pipeConn) Write(p []byte) (int, error) { return c.f.Write(p) }

func (c *pipeConn) Close() error {
	if c.server {
		h := windows.Handle(c.f.Fd())
		windows.FlushFileBuffers(h)
		windows.DisconnectNamedPipe(h)
	}
	return c.f.Close()
}

func (c *pipeConn) LocalAddr() net.Addr              { return pipeAddr{} }
func (c *pipeConn) RemoteAddr() net.Addr             { return pipeAddr{} }
func (c *pipeConn) SetDeadline(time.Time) error      { return nil }
func (c *pipeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *pipeConn) SetWriteDeadline(time.Time) error { return nil }

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return DefaultSocket }

var waitNamedPipeProc = windows.NewLazySystemDLL("kernel32.dll").NewProc("WaitNamedPipeW")

// waitNamedPipe blocks until an instance of the pipe is free, or ms elapse.
func waitNamedPipe(name string, ms uint32) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return
	}
	waitNamedPipeProc.Call(uintptr(unsafe.Pointer(p)), uintptr(ms))
}

// dial opens the pipe. A busy pipe (all instances in use) is retried briefly.
func dial(name string) (net.Conn, error) {
	var last error
	for i := 0; i < 20; i++ {
		f, err := os.OpenFile(name, os.O_RDWR, 0)
		if err == nil {
			return &pipeConn{f: f}, nil
		}
		last = err
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) {
			break
		}
		waitNamedPipe(name, 250)
	}
	return nil, last
}

// pipeListener accepts connections on a named pipe. Each accept consumes the
// pending instance and creates the next one, so clients never see the pipe as
// missing between two connections.
type pipeListener struct {
	name      string
	sa        *windows.SecurityAttributes
	mu        sync.Mutex
	pending   windows.Handle // the instance waiting for the next client; 0 while Accept owns it
	accepting bool           // an Accept is waiting in ConnectNamedPipe
	closed    bool
}

// Listen creates the control pipe. On Windows the group argument is not used:
// access is set by the pipe's security descriptor.
func Listen(name string, _ int) (net.Listener, error) {
	sd, err := windows.SecurityDescriptorFromString(pipeSDDL)
	if err != nil {
		return nil, fmt.Errorf("pipe security: %w", err)
	}
	l := &pipeListener{name: name, sa: &windows.SecurityAttributes{
		Length:             uint32(64),
		SecurityDescriptor: sd,
	}}
	h, err := l.instance(true)
	if err != nil {
		return nil, err
	}
	l.pending = h
	return l, nil
}

func (l *pipeListener) instance(first bool) (windows.Handle, error) {
	flags := uint32(windows.PIPE_ACCESS_DUPLEX)
	if first {
		flags |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	name, err := windows.UTF16PtrFromString(l.name)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateNamedPipe(name, flags,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT,
		windows.PIPE_UNLIMITED_INSTANCES, 64*1024, 64*1024, 0, l.sa)
	if err != nil {
		return 0, fmt.Errorf("create pipe %s: %w", l.name, err)
	}
	return h, nil
}

// Accept waits for a client. Accept owns the pending instance while it waits;
// Close unblocks the wait by connecting once, then Accept closes the instance.
func (l *pipeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if l.closed || l.pending == 0 {
		l.mu.Unlock()
		return nil, net.ErrClosed
	}
	h := l.pending
	l.pending = 0
	l.accepting = true
	l.mu.Unlock()

	err := windows.ConnectNamedPipe(h, nil)

	l.mu.Lock()
	l.accepting = false
	closed := l.closed
	l.mu.Unlock()
	if closed {
		windows.CloseHandle(h)
		return nil, net.ErrClosed
	}
	if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		windows.CloseHandle(h)
		return nil, err
	}
	next, err := l.instance(false)
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	l.mu.Lock()
	l.pending = next
	l.mu.Unlock()
	return &pipeConn{f: os.NewFile(uintptr(h), l.name), server: true}, nil
}

// Close stops the listener. If an Accept is waiting, one dummy connection
// releases it; the waiting Accept then closes its instance.
func (l *pipeListener) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	waiting := l.accepting
	idle := l.pending
	l.pending = 0
	l.mu.Unlock()

	if idle != 0 {
		windows.CloseHandle(idle)
	}
	if waiting {
		if c, err := os.OpenFile(l.name, os.O_RDWR, 0); err == nil {
			c.Close()
		}
	}
	return nil
}

func (l *pipeListener) Addr() net.Addr { return pipeAddr{} }
