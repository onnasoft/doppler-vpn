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

//go:build linux

package netcfg

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestSetResolversRestoresRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resolv.conf")
	orig := "nameserver 172.17.0.1\nsearch example\n"
	if err := os.WriteFile(path, []byte(orig), 0o640); err != nil {
		t.Fatal(err)
	}
	restore, err := setResolvers(path, []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("1.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	want := "# written by doppler-vpn while the tunnel is up\nnameserver 1.1.1.1\nnameserver 1.0.0.1\n"
	if string(got) != want {
		t.Fatalf("resolv.conf = %q, want %q", got, want)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if string(got) != orig {
		t.Fatalf("restored = %q, want %q", got, orig)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v, want 0640", info.Mode().Perm())
	}
}

func TestSetResolversRestoresSymlink(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "stub")
	path := filepath.Join(dir, "resolv.conf")
	if err := os.WriteFile(stub, []byte("nameserver 127.0.0.53\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(stub, path); err != nil {
		t.Fatal(err)
	}
	restore, err := setResolvers(path, []netip.Addr{netip.MustParseAddr("1.1.1.1")})
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(path); info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("symlink should have been replaced while the tunnel is up")
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	target, err := os.Readlink(path)
	if err != nil || target != stub {
		t.Fatalf("symlink target = %q, %v; want %q", target, err, stub)
	}
}
