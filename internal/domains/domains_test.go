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

package domains

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseText(t *testing.T) {
	got, err := ParseText("Intranet.Example.com.\nbanco.co, webmail.co\r\n\n  bank.co  ")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"banco.co", "bank.co", "intranet.example.com", "webmail.co"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestNormalizeRejectsBadNames(t *testing.T) {
	bad := []string{
		"*.example.com",
		"http://example.com",
		"example.com/path",
		"exa mple.com",
		"a..b.com",
		"-x.com.",
		strings.Repeat("a", 64) + ".com",
	}
	for _, b := range bad {
		if _, err := Normalize([]string{b}); err == nil {
			t.Errorf("%q accepted, want error", b)
		}
	}
	if _, err := Normalize([]string{"ok-name_1.example.com"}); err != nil {
		t.Errorf("valid name rejected: %v", err)
	}
}

func TestNormalizeLimit(t *testing.T) {
	var names []string
	for i := 0; i <= MaxNames; i++ {
		names = append(names, fmt.Sprintf("h%d.example.com", i))
	}
	if _, err := Normalize(names); err == nil {
		t.Fatal("list over the limit accepted")
	}
}

func TestLookupLocalhost(t *testing.T) {
	addrs, err := Lookup(context.Background(), "localhost")
	if err != nil || len(addrs) == 0 || !addrs[0].Is4() {
		t.Fatalf("localhost gave %v, %v", addrs, err)
	}
	if _, err := Lookup(context.Background(), "no-such-host.invalid"); err == nil {
		t.Fatal("unknown name resolved")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "excluded-domains.txt")
	list, err := Load(path)
	if err != nil || len(list) != 0 {
		t.Fatalf("missing file: %v %v", list, err)
	}
	want := []string{"bank.co", "intranet.example.com"}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("permissions %o", info.Mode().Perm())
	}
}
