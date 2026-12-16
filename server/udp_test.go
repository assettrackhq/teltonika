package server

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/assettrackhq/teltonika"
)

const udpIMEI = "352093086403655"

// serveUDP serves cfg on a loopback UDP port and returns it with the server.
func serveUDP(t *testing.T, cfg Config) (*Server, net.Addr) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(cfg)
	served := make(chan error, 1)
	go func() { served <- srv.ServeUDP(pc) }()
	t.Cleanup(func() {
		_ = srv.Close()
		if err := <-served; err != nil {
			t.Errorf("ServeUDP: %v", err)
		}
	})
	return srv, pc.LocalAddr()
}

// dialUDP is a tracker on its own loopback port.
func dialUDP(t *testing.T, addr net.Addr) net.Conn {
	t.Helper()
	conn, err := net.Dial("udp", addr.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestUDPRecordsAcknowledged(t *testing.T) {
	got := make(chan string, 1)
	_, addr := serveUDP(t, Config{OnAVL: func(s *Session, avl *teltonika.AVL) error {
		got <- s.IMEI()
		return nil
	}})
	conn := dialUDP(t, addr)
	send(t, conn, vector(t, "codec8-udp"))
	expect(t, conn, unhex("0005cafe010501"))
	if imei := wait(t, got); imei != udpIMEI {
		t.Fatalf("IMEI %q", imei)
	}
}

func TestUDPRecordsRefusedByHandler(t *testing.T) {
	_, addr := serveUDP(t, Config{OnAVL: func(*Session, *teltonika.AVL) error { return errors.New("store down") }})
	conn := dialUDP(t, addr)
	send(t, conn, vector(t, "codec8-udp"))
	silent(t, conn)
}

func TestUDPAcceptAskedPerDatagramUntilAccepted(t *testing.T) {
	asked := make(chan string, 2)
	_, addr := serveUDP(t, Config{Accept: func(imei string, _ net.Addr) bool {
		asked <- imei
		return false
	}})
	conn := dialUDP(t, addr)
	send(t, conn, vector(t, "codec8-udp"))
	silent(t, conn)
	send(t, conn, vector(t, "codec8-udp"))
	silent(t, conn)
	if wait(t, asked) != udpIMEI || wait(t, asked) != udpIMEI {
		t.Fatal("Accept not asked for each datagram")
	}
}

func TestUDPTCPShapedFromUnknownAddressDropped(t *testing.T) {
	texts := make(chan struct{}, 1)
	_, addr := serveUDP(t, Config{OnText: func(*Session, *teltonika.Message) { texts <- struct{}{} }})
	conn := dialUDP(t, addr)
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec12, Type: teltonika.TypeResponse, Payload: []byte("hi"),
	}))
	silent(t, conn)
	if len(texts) != 0 {
		t.Fatal("OnText called for an address no session holds")
	}
}

func TestUDPCommand(t *testing.T) {
	opened := make(chan *Session, 1)
	_, addr := serveUDP(t, Config{OnOpen: func(s *Session) { opened <- s }})
	conn := dialUDP(t, addr)
	send(t, conn, vector(t, "codec8-udp"))
	expect(t, conn, unhex("0005cafe010501"))
	sess := wait(t, opened)

	answer := make(chan string, 1)
	go func() {
		text, err := sess.Command(context.Background(), "getver")
		if err != nil {
			text = err.Error()
		}
		answer <- text
	}()
	expect(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec12, Type: teltonika.TypeCommand, Payload: []byte("getver"),
	}))
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec12, Type: teltonika.TypeResponse, Payload: []byte("Ver:03.27"),
	}))
	if got := wait(t, answer); got != "Ver:03.27" {
		t.Fatalf("Command = %q", got)
	}
}

func TestUDPBadDatagramFromKnownAddress(t *testing.T) {
	bad := make(chan error, 1)
	_, addr := serveUDP(t, Config{OnBadPacket: func(_ *Session, _ []byte, err error) { bad <- err }})
	conn := dialUDP(t, addr)
	send(t, conn, vector(t, "codec8-udp"))
	expect(t, conn, unhex("0005cafe010501"))
	send(t, conn, unhex("00ff0001"))
	if err := wait(t, bad); !errors.Is(err, teltonika.ErrShort) {
		t.Fatalf("OnBadPacket err %v", err)
	}
}

func TestUDPSilenceCloses(t *testing.T) {
	gone := make(chan error, 1)
	srv, addr := serveUDP(t, Config{
		ReadTimeout: 100 * time.Millisecond,
		OnClose:     func(_ *Session, err error) { gone <- err },
	})
	conn := dialUDP(t, addr)
	send(t, conn, vector(t, "codec8-udp"))
	expect(t, conn, unhex("0005cafe010501"))
	var ne net.Error
	if err := wait(t, gone); !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("OnClose err %v, want a timeout", err)
	}
	if _, ok := srv.Session(udpIMEI); ok {
		t.Fatal("session still registered")
	}
}
