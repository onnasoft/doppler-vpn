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
