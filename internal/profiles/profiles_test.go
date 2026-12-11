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

package profiles

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestValidate(t *testing.T) {
	good := Profile{Name: "casa", URL: "https://vpn.example.com:443/.well-known/masque/ip/", User: "alice"}
	if err := Validate(good); err != nil {
		t.Fatalf("valid profile rejected: %v", err)
	}
	bad := []Profile{
		{Name: "", URL: good.URL, User: "alice"},
		{Name: "  ", URL: good.URL, User: "alice"},
		{Name: "x", URL: "http://vpn.example.com/", User: "alice"},
		{Name: "x", URL: "vpn.example.com", User: "alice"},
		{Name: "x", URL: "https://", User: "alice"},
		{Name: "x", URL: good.URL, User: ""},
	}
	for _, p := range bad {
		if err := Validate(p); err == nil {
			t.Errorf("profile %+v accepted, want error", p)
		}
	}
}

func TestUpsertReplacesByNameAndSorts(t *testing.T) {
	var list []Profile
	list = Upsert(list, Profile{Name: "b", URL: "https://b.example/", User: "u"})
	list = Upsert(list, Profile{Name: "a", URL: "https://a.example/", User: "u"})
	list = Upsert(list, Profile{Name: "b", URL: "https://b2.example/", User: "v"})

	want := []Profile{
		{Name: "a", URL: "https://a.example/", User: "u"},
		{Name: "b", URL: "https://b2.example/", User: "v"},
	}
	if !reflect.DeepEqual(list, want) {
		t.Fatalf("got %+v, want %+v", list, want)
	}
}

func TestRemoveAndFind(t *testing.T) {
	list := []Profile{{Name: "a", URL: "https://a/", User: "u"}, {Name: "b", URL: "https://b/", User: "u"}}
	if _, ok := Find(list, "b"); !ok {
		t.Fatal("b not found")
	}
	list = Remove(list, "a")
	if _, ok := Find(list, "a"); ok {
		t.Fatal("a still present after Remove")
	}
	if got := Names(list); !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("names = %v", got)
	}
}

func TestStoreRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(filepath.Join(dir, "sub", "profiles.json"))

	list, err := s.Load()
	if err != nil || len(list) != 0 {
		t.Fatalf("missing file: list=%v err=%v, want empty and nil", list, err)
	}

	want := []Profile{{Name: "casa", URL: "https://vpn.example.com/", User: "alice"}}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip: got %+v, want %+v", got, want)
	}

	info, err := os.Stat(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("permissions %o, want 600", perm)
	}
}

func TestStoreRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path).Load(); err == nil {
		t.Fatal("corrupt file accepted")
	}
}
