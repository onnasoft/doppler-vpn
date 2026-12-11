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

// Package ctl is the control socket between the GUI or CLI and the daemon. The
// protocol is one JSON request and one JSON response per connection. The
// password travels only in the connect request and is never logged or echoed.
package ctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/onnasoft/doppler-vpn/internal/domains"
	"github.com/onnasoft/doppler-vpn/internal/session"
)

// Request is one command.
type Request struct {
	Cmd      string `json:"cmd"` // "connect", "disconnect" or "status"
	URL      string `json:"url,omitempty"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	// Exclude are host names that bypass the tunnel. The daemon checks them.
	Exclude []string `json:"exclude,omitempty"`
}

// Response is the answer to one command.
type Response struct {
	OK     bool           `json:"ok"`
	Error  string         `json:"error,omitempty"`
	Status session.Status `json:"status"`
}

// connectTimeout bounds how long a connect request may take.
const connectTimeout = 30 * time.Second

// Server answers requests on a listener for one session manager. The TUN device
// name is fixed by the daemon, not by the client.
type Server struct {
	m   *session.Manager
	tun string
}

// NewServer returns a server that uses m and the TUN device named tun.
func NewServer(m *session.Manager, tun string) *Server {
	return &Server{m: m, tun: tun}
}

// Serve accepts connections until the listener is closed.
func (s *Server) Serve(l net.Listener) error {
	for {
		c, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go s.handle(c)
	}
}

func (s *Server) handle(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(connectTimeout + 5*time.Second))
	var req Request
	if err := json.NewDecoder(c).Decode(&req); err != nil {
		write(c, Response{Error: "invalid request"})
		return
	}
	write(c, s.do(req))
}

func (s *Server) do(req Request) Response {
	switch req.Cmd {
	case "status":
		return Response{OK: true, Status: s.m.Status()}
	case "disconnect":
		if err := s.m.Disconnect(); err != nil {
			return Response{Error: err.Error(), Status: s.m.Status()}
		}
		return Response{OK: true, Status: s.m.Status()}
	case "connect":
		if req.URL == "" || req.User == "" || req.Password == "" {
			return Response{Error: "url, user and password are required", Status: s.m.Status()}
		}
		exclude, err := domains.Normalize(req.Exclude)
		if err != nil {
			return Response{Error: "excluded domains: " + err.Error(), Status: s.m.Status()}
		}
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		err = s.m.Connect(ctx, session.Params{
			URL: req.URL, User: req.User, Password: req.Password, TUN: s.tun,
			Exclude: exclude,
		})
		if err != nil {
			return Response{Error: err.Error(), Status: s.m.Status()}
		}
		return Response{OK: true, Status: s.m.Status()}
	default:
		return Response{Error: fmt.Sprintf("unknown command %q", req.Cmd), Status: s.m.Status()}
	}
}

func write(c net.Conn, r Response) {
	json.NewEncoder(c).Encode(r)
}

// Send makes one request to the daemon at socket and returns its response.
func Send(socket string, req Request) (Response, error) {
	c, err := dial(socket)
	if err != nil {
		return Response{}, fmt.Errorf("cannot reach the doppler-vpn service at %s: %w", socket, err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(connectTimeout + 5*time.Second))
	if err := json.NewEncoder(c).Encode(req); err != nil {
		return Response{}, err
	}
	var resp Response
	if err := json.NewDecoder(c).Decode(&resp); err != nil {
		return Response{}, err
	}
	return resp, nil
}
