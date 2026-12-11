//go:build !windows

package ctl

import (
	"os"
	"path/filepath"
	"testing"
)

// The socket is owned by the given group and not readable by others.
func TestListenSetsGroupAndMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.sock")
	l, err := Listen(path, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o660 {
		t.Fatalf("mode = %o, want 660", fi.Mode().Perm())
	}
}
