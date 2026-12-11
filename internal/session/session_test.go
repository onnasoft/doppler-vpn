package session

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/onnasoft/doppler-vpn/internal/client"
	"github.com/onnasoft/doppler-vpn/internal/netcfg"
)

type nopDev struct{}

func (nopDev) Read([]byte) (int, error)    { return 0, io.EOF }
func (nopDev) Write(b []byte) (int, error) { return len(b), nil }
func (nopDev) Close() error                { return nil }

type fakeUndo struct{ calls atomic.Int32 }

func (f *fakeUndo) Undo() error { f.calls.Add(1); return nil }

// fakeConn is a client session whose Conn can be closed without a network.
func fakeSession() *client.Session {
	return &client.Session{
		Address: netip.MustParsePrefix("10.66.0.2/32"),
		Server:  netip.MustParseAddr("192.0.2.10"),
	}
}

func okDeps(run func(ctx context.Context) error) (Deps, *fakeUndo) {
	undo := &fakeUndo{}
	return Deps{
		Dial: func(context.Context, client.Options) (*client.Session, error) {
			return fakeSession(), nil
		},
		OpenTUN: func(string) (io.ReadWriteCloser, error) { return nopDev{}, nil },
		Apply:   func(netcfg.Config) (Undoer, error) { return undo, nil },
		Run: func(ctx context.Context, _ *client.Session, _ io.ReadWriter) error {
			return run(ctx)
		},
	}, undo
}

// Connect returns once the connection is up, reports its address, and
// Disconnect restores the network.
func TestConnectAndDisconnect(t *testing.T) {
	deps, undo := okDeps(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	m := New(deps)

	if err := m.Connect(context.Background(), Params{URL: "https://x/.well-known/masque/ip/"}); err != nil {
		t.Fatal(err)
	}
	st := m.Status()
	if st.State != Connected || st.Address != "10.66.0.2/32" {
		t.Fatalf("status after connect = %+v", st)
	}
	if err := m.Connect(context.Background(), Params{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second connect = %v, want ErrBusy", err)
	}

	if err := m.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := m.Status(); got.State != Disconnected || got.Error != "" {
		t.Fatalf("status after disconnect = %+v", got)
	}
	if undo.calls.Load() != 1 {
		t.Fatalf("network restored %d times, want 1", undo.calls.Load())
	}
}

// A dial failure leaves nothing configured and reports the error.
func TestConnectFailureReportsError(t *testing.T) {
	deps, undo := okDeps(nil)
	deps.Dial = func(context.Context, client.Options) (*client.Session, error) {
		return nil, errors.New("the proxy refused the credentials (407)")
	}
	m := New(deps)
	if err := m.Connect(context.Background(), Params{}); err == nil {
		t.Fatal("connect succeeded")
	}
	st := m.Status()
	if st.State != Disconnected || st.Error == "" {
		t.Fatalf("status = %+v", st)
	}
	if undo.calls.Load() != 0 {
		t.Fatal("network was changed although the dial failed")
	}
}

// When the session drops by itself, the network is restored and the error is kept.
func TestSessionDropRestoresNetwork(t *testing.T) {
	dropped := make(chan struct{})
	deps, undo := okDeps(func(context.Context) error {
		close(dropped)
		return errors.New("connection lost")
	})
	m := New(deps)
	if err := m.Connect(context.Background(), Params{}); err != nil {
		t.Fatal(err)
	}
	<-dropped
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if m.Status().State == Disconnected {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	st := m.Status()
	if st.State != Disconnected || st.Error != "connection lost" {
		t.Fatalf("status after drop = %+v", st)
	}
	if undo.calls.Load() != 1 {
		t.Fatalf("network restored %d times, want 1", undo.calls.Load())
	}
}

// Disconnect with nothing connected is a no-op.
func TestDisconnectWhenIdle(t *testing.T) {
	m := New(Deps{})
	if err := m.Disconnect(); err != nil {
		t.Fatal(err)
	}
}
