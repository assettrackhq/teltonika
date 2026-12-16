package server

import (
	"errors"
	"net"
	"testing"
)

func TestHandshakeAccept(t *testing.T) {
	opened := make(chan *Session, 1)
	srv := start(t, Config{OnOpen: func(s *Session) { opened <- s }})
	login(t, srv)
	if s := wait(t, opened); s.IMEI() != testIMEI {
		t.Fatalf("IMEI %q", s.IMEI())
	}
	if _, ok := srv.Session(testIMEI); !ok {
		t.Fatal("session not registered")
	}
}

func TestHandshakeRefuse(t *testing.T) {
	calls := make(chan string, 2)
	srv := start(t, Config{
		Accept:  func(string, net.Addr) bool { return false },
		OnOpen:  func(*Session) { calls <- "open" },
		OnClose: func(*Session, error) { calls <- "close" },
	})
	conn := dial(t, srv)
	send(t, conn, imeiPacket)
	expect(t, conn, []byte{0x00})
	closed(t, conn)
	if _, ok := srv.Session(testIMEI); ok {
		t.Fatal("refused IMEI registered")
	}
	select {
	case c := <-calls:
		t.Fatalf("%s called for a refused IMEI", c)
	default:
	}
}

func TestDataBeforeHandshakeCloses(t *testing.T) {
	srv := start(t, Config{})
	conn := dial(t, srv)
	send(t, conn, vector(t, "codec8-tcp1"))
	closed(t, conn)
}

func TestSecondIMEIIsBadPacket(t *testing.T) {
	bad := make(chan error, 1)
	srv := start(t, Config{OnBadPacket: func(_ *Session, _ []byte, err error) { bad <- err }})
	conn := login(t, srv)
	send(t, conn, imeiPacket)
	if err := wait(t, bad); !errors.Is(err, ErrUnexpected) {
		t.Fatalf("err %v, want ErrUnexpected", err)
	}
	send(t, conn, vector(t, "codec8-tcp1"))
	expect(t, conn, ack(1))
}

func TestSameIMEIReplacesSession(t *testing.T) {
	srv := start(t, Config{})
	first := login(t, srv)
	second := login(t, srv)
	closed(t, first)
	s, ok := srv.Session(testIMEI)
	if !ok || s.RemoteAddr().String() != second.LocalAddr().String() {
		t.Fatal("registry does not hold the second connection")
	}
}

func TestShortIMEICloses(t *testing.T) {
	srv := start(t, Config{})
	conn := dial(t, srv)
	send(t, conn, append([]byte{0x00, 0x05}, "12345"...))
	closed(t, conn)
}
