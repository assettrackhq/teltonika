package server

import (
	"context"
	"errors"
	"net"
	"syscall"
	"testing"
	"time"

	"github.com/assettrackhq/teltonika"
)

func TestOversizedPacketCloses(t *testing.T) {
	gone := make(chan error, 1)
	srv := start(t, Config{OnClose: func(_ *Session, err error) { gone <- err }})
	conn := login(t, srv)
	send(t, conn, unhex("000000000010000008010000"))
	closed(t, conn)
	if err := wait(t, gone); !errors.Is(err, teltonika.ErrTooBig) {
		t.Fatalf("OnClose err %v, want ErrTooBig", err)
	}
}

func TestSilenceTimesOut(t *testing.T) {
	gone := make(chan error, 1)
	srv := start(t, Config{
		ReadTimeout: 100 * time.Millisecond,
		OnClose:     func(_ *Session, err error) { gone <- err },
	})
	conn := login(t, srv)
	closed(t, conn)
	var ne net.Error
	if err := wait(t, gone); !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("OnClose err %v, want a timeout", err)
	}
}

func TestMaxConns(t *testing.T) {
	srv := start(t, Config{MaxConns: 1})
	login(t, srv)
	closed(t, dial(t, srv))
}

func TestShutdownClosesEverySession(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{}, 3)
	srv := New(Config{OnClose: func(*Session, error) { gone <- struct{}{} }})
	served := make(chan error, 1)
	go func() { served <- srv.Serve(l) }()
	h := &harness{srv, l.Addr().String()}
	for i := 0; i < 3; i++ {
		conn := login(t, h)
		send(t, conn, vector(t, "codec8-tcp1"))
		expect(t, conn, ack(1))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := <-served; err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if len(gone) != 3 {
		t.Fatalf("OnClose called %d times, want 3", len(gone))
	}
}

// flakyListener fails its first Accept as a process out of descriptors does.
type flakyListener struct {
	net.Listener
	failed bool
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if !l.failed {
		l.failed = true
		return nil, &net.OpError{Op: "accept", Net: "tcp", Err: syscall.EMFILE}
	}
	return l.Listener.Accept()
}

func TestServeOutlivesAcceptError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Config{})
	served := make(chan error, 1)
	go func() { served <- srv.Serve(&flakyListener{Listener: l}) }()
	t.Cleanup(func() {
		_ = srv.Close()
		if err := <-served; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	login(t, &harness{srv, l.Addr().String()})
}
