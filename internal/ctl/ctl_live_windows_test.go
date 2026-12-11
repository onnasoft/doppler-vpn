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
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestLiveServiceConnect drives the installed DopplerVPN service the way the GUI
// does: connect, status, disconnect. It needs the service running and changes
// the network, so it runs only when DOPPLER_LIVE_URL, DOPPLER_LIVE_USER and
// DOPPLER_LIVE_PASSWORD are set. The password is read from the environment only.
func TestLiveServiceConnect(t *testing.T) {
	url, user, pass := os.Getenv("DOPPLER_LIVE_URL"), os.Getenv("DOPPLER_LIVE_USER"), os.Getenv("DOPPLER_LIVE_PASSWORD")
	if url == "" || user == "" || pass == "" {
		t.Skip("set DOPPLER_LIVE_URL, DOPPLER_LIVE_USER and DOPPLER_LIVE_PASSWORD to test the live service")
	}
	var exclude []string
	if v := os.Getenv("DOPPLER_LIVE_EXCLUDE"); v != "" {
		exclude = strings.Split(v, ",")
	}
	resp, err := Send(DefaultSocket, Request{Cmd: "connect", URL: url, User: user, Password: pass, Exclude: exclude})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if !resp.OK {
		t.Fatalf("connect refused: %s", resp.Error)
	}
	t.Logf("connected: state %v", resp.Status.State)

	st, err := Send(DefaultSocket, Request{Cmd: "status"})
	if err != nil || !st.OK {
		t.Fatalf("status: %v %+v", err, st)
	}
	t.Logf("status: %+v", st.Status)

	// Keep the tunnel up for DOPPLER_LIVE_HOLD seconds, so the caller can test it.
	if secs, err := strconv.Atoi(os.Getenv("DOPPLER_LIVE_HOLD")); err == nil && secs > 0 {
		time.Sleep(time.Duration(secs) * time.Second)
	}

	d, err := Send(DefaultSocket, Request{Cmd: "disconnect"})
	if err != nil || !d.OK {
		t.Fatalf("disconnect: %v %+v", err, d)
	}
}
