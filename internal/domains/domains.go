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

// Package domains holds the list of host names that bypass the tunnel. The
// tunnel routes by address, so each name is resolved to its IPv4 addresses and
// those addresses keep a direct route. Subdomains are not matched: a name
// must be listed as written.
package domains

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// MaxNames bounds the list, so a long list cannot make every refresh slow.
const MaxNames = 200

// Normalize checks names and returns them lowercase, without a trailing dot,
// sorted and without duplicates. A name is one or more labels of letters,
// digits, hyphens or underscores, separated by dots.
func Normalize(names []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, raw := range names {
		n := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
		if n == "" {
			continue
		}
		if !validName(n) {
			return nil, fmt.Errorf("%q is not a host name (letters, digits, hyphens and dots only)", raw)
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) > MaxNames {
		return nil, fmt.Errorf("at most %d names, got %d", MaxNames, len(out))
	}
	sort.Strings(out)
	return out, nil
}

// ParseText splits text on new lines, commas and spaces and normalizes the names.
func ParseText(text string) ([]string, error) {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ' ' || r == '\t'
	})
	return Normalize(fields)
}

func validName(n string) bool {
	if len(n) > 253 {
		return false
	}
	for _, label := range strings.Split(n, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
			if !ok {
				return false
			}
		}
	}
	return true
}

// Lookup returns the IPv4 addresses of one name, without duplicates.
func Lookup(ctx context.Context, name string) ([]netip.Addr, error) {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", name)
	if err != nil {
		return nil, err
	}
	seen := map[netip.Addr]bool{}
	var out []netip.Addr
	for _, ip := range ips {
		ip = ip.Unmap() // the resolver may return IPv4 as ::ffff:a.b.c.d
		if ip.Is4() && !seen[ip] {
			seen[ip] = true
			out = append(out, ip)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s has no IPv4 address", name)
	}
	return out, nil
}

// DefaultPath is the file the window uses: excluded-domains.txt in the user's
// configuration directory, under doppler-vpn.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "doppler-vpn", "excluded-domains.txt"), nil
}

// Load reads the list from path, one name per line. A missing file is an empty list.
func Load(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseText(string(data))
}

// Save writes the names to path, one per line, readable by the user only.
func Save(path string, names []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var b strings.Builder
	for _, n := range names {
		b.WriteString(n)
		b.WriteByte('\n')
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
