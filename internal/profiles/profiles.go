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

// Package profiles keeps the saved server settings of the client: a name, the
// CONNECT-IP URL and the user name. The password is never stored; the window
// asks for it at each connection.
package profiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Profile is one saved server.
type Profile struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	User string `json:"user"`
}

// Validate reports whether p can be saved: it needs a name, and a URL with the
// https scheme and a host.
func Validate(p Profile) error {
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("the server needs a name")
	}
	u, err := url.Parse(p.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("the server URL must start with https:// and include a host")
	}
	if strings.TrimSpace(p.User) == "" {
		return errors.New("the server needs a user name")
	}
	return nil
}

// Upsert returns list with p added, or with the entry of the same name replaced.
// The result is sorted by name.
func Upsert(list []Profile, p Profile) []Profile {
	out := make([]Profile, 0, len(list)+1)
	replaced := false
	for _, q := range list {
		if q.Name == p.Name {
			out = append(out, p)
			replaced = true
			continue
		}
		out = append(out, q)
	}
	if !replaced {
		out = append(out, p)
	}
	sortByName(out)
	return out
}

// Remove returns list without the entry called name.
func Remove(list []Profile, name string) []Profile {
	out := make([]Profile, 0, len(list))
	for _, q := range list {
		if q.Name != name {
			out = append(out, q)
		}
	}
	return out
}

// Find returns the entry called name.
func Find(list []Profile, name string) (Profile, bool) {
	for _, q := range list {
		if q.Name == name {
			return q, true
		}
	}
	return Profile{}, false
}

// Names returns the names in list, in order.
func Names(list []Profile) []string {
	names := make([]string, 0, len(list))
	for _, q := range list {
		names = append(names, q.Name)
	}
	return names
}

func sortByName(list []Profile) {
	sort.SliceStable(list, func(i, j int) bool { return list[i].Name < list[j].Name })
}

// DefaultPath is the file the window uses: profiles.json in the user's
// configuration directory, under doppler-vpn.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "doppler-vpn", "profiles.json"), nil
}

// Store reads and writes the profiles file.
type Store struct {
	path string
}

// NewStore returns a store that uses the file at path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Load returns the saved profiles, sorted by name. A missing file means none.
func (s *Store) Load() ([]Profile, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Profile
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	sortByName(list)
	return list, nil
}

// Save replaces the file with list. It writes a temporary file and renames it,
// so a failure does not leave a half-written file. The file is readable by the
// user only.
func (s *Store) Save(list []Profile) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
