package server

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/assettrackhq/teltonika"
)

type cmdResult struct {
	text string
	err  error
}

func readCommand(t *testing.T, conn net.Conn) teltonika.Message {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	pkt := make([]byte, 8)
	if _, err := io.ReadFull(conn, pkt); err != nil {
		t.Fatalf("reading command header: %v", err)
	}
	rest := make([]byte, binary.BigEndian.Uint32(pkt[4:8])+4)
	if _, err := io.ReadFull(conn, rest); err != nil {
		t.Fatalf("reading command body: %v", err)
	}
	data, err := teltonika.Data(append(pkt, rest...))
	if err != nil {
		t.Fatal(err)
	}
	var m teltonika.Message
	if err := teltonika.DecodeMessage(&m, data); err != nil {
		t.Fatal(err)
	}
	m.Payload = append([]byte(nil), m.Payload...)
	return m
}

func openSession(ch chan *Session) Config {
	return Config{OnOpen: func(s *Session) { ch <- s }}
}

func goCommand(s *Session, codec int, text string) <-chan cmdResult {
	res := make(chan cmdResult, 1)
	go func() {
		var r cmdResult
		var err error
		if codec == teltonika.Codec14 {
			r.text, err = s.CommandIMEI(context.Background(), text)
		} else {
			r.text, err = s.Command(context.Background(), text)
		}
		r.err = err
		res <- r
	}()
	return res
}

func TestCommandCodec12RoundTrip(t *testing.T) {
	opened := make(chan *Session, 1)
	srv := start(t, openSession(opened))
	conn := login(t, srv)
	sess := wait(t, opened)
	res := goCommand(sess, teltonika.Codec12, "getinfo")
	m := readCommand(t, conn)
	if m.Codec != teltonika.Codec12 || m.Type != teltonika.TypeCommand || string(m.Payload) != "getinfo" {
		t.Fatalf("command = %+v", m)
	}
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec12, Type: teltonika.TypeResponse, Payload: []byte("INI:ok"),
	}))
	if r := wait(t, res); r.err != nil || r.text != "INI:ok" {
		t.Fatalf("Command = %q, %v", r.text, r.err)
	}
}

func TestCommandCodec14(t *testing.T) {
	opened := make(chan *Session, 1)
	srv := start(t, openSession(opened))
	conn := login(t, srv)
	sess := wait(t, opened)
	imei, err := teltonika.PackIMEI(testIMEI)
	if err != nil {
		t.Fatal(err)
	}
	res := goCommand(sess, teltonika.Codec14, "getver")
	m := readCommand(t, conn)
	if m.Codec != teltonika.Codec14 || m.Type != teltonika.TypeCommand || m.IMEI != imei || string(m.Payload) != "getver" {
		t.Fatalf("command = %+v", m)
	}
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec14, Type: teltonika.TypeResponse, IMEI: imei, Payload: []byte("Ver:1"),
	}))
	if r := wait(t, res); r.err != nil || r.text != "Ver:1" {
		t.Fatalf("CommandIMEI = %q, %v", r.text, r.err)
	}

	res = goCommand(sess, teltonika.Codec14, "getver")
	readCommand(t, conn)
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec14, Type: teltonika.TypeNACK, IMEI: imei,
	}))
	if r := wait(t, res); !errors.Is(r.err, ErrWrongIMEI) {
		t.Fatalf("CommandIMEI nACK err = %v", r.err)
	}
}

func TestCommandLateAnswerDropped(t *testing.T) {
	opened := make(chan *Session, 1)
	srv := start(t, Config{
		LateAnswer: 2 * time.Second,
		OnOpen:     func(s *Session) { opened <- s },
	})
	conn := login(t, srv)
	sess := wait(t, opened)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	text, err := sess.Command(ctx, "a")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Command = %q, %v", text, err)
	}
	if m := readCommand(t, conn); string(m.Payload) != "a" {
		t.Fatalf("payload %q", m.Payload)
	}
	res := goCommand(sess, teltonika.Codec12, "b")
	silent(t, conn)
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec12, Type: teltonika.TypeResponse, Payload: []byte("a-late"),
	}))
	if m := readCommand(t, conn); string(m.Payload) != "b" {
		t.Fatalf("payload %q", m.Payload)
	}
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec12, Type: teltonika.TypeResponse, Payload: []byte("b-ok"),
	}))
	if r := wait(t, res); r.err != nil || r.text != "b-ok" {
		t.Fatalf("second Command = %q, %v", r.text, r.err)
	}
}

func TestCommandNoLateAnswerCloses(t *testing.T) {
	opened := make(chan *Session, 1)
	srv := start(t, Config{
		LateAnswer: 300 * time.Millisecond,
		OnOpen:     func(s *Session) { opened <- s },
	})
	conn := login(t, srv)
	sess := wait(t, opened)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := sess.Command(ctx, "a"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Command err = %v", err)
	}
	if m := readCommand(t, conn); string(m.Payload) != "a" {
		t.Fatalf("payload %q", m.Payload)
	}
	res := goCommand(sess, teltonika.Codec12, "b")
	closed(t, conn)
	if r := wait(t, res); !errors.Is(r.err, ErrClosed) {
		t.Fatalf("second Command = %q, %v", r.text, r.err)
	}
}

func TestCommandWaitsForAVL(t *testing.T) {
	opened := make(chan *Session, 1)
	entered := make(chan struct{})
	release := make(chan struct{})
	srv := start(t, Config{
		OnOpen: func(s *Session) { opened <- s },
		OnAVL: func(*Session, *teltonika.AVL) error {
			close(entered)
			<-release
			return nil
		},
	})
	conn := login(t, srv)
	sess := wait(t, opened)
	send(t, conn, vector(t, "codec8-tcp1"))
	wait(t, entered)
	res := goCommand(sess, teltonika.Codec12, "x")
	silent(t, conn)
	close(release)
	expect(t, conn, ack(1))
	if m := readCommand(t, conn); string(m.Payload) != "x" {
		t.Fatalf("payload %q", m.Payload)
	}
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec12, Type: teltonika.TypeResponse, Payload: []byte("x-ok"),
	}))
	if r := wait(t, res); r.err != nil || r.text != "x-ok" {
		t.Fatalf("Command = %q, %v", r.text, r.err)
	}
}
