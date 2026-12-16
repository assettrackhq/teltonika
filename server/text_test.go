package server

import (
	"context"
	"errors"
	"testing"

	"github.com/assettrackhq/teltonika"
)

func TestOnText(t *testing.T) {
	texts := make(chan teltonika.Message, 2)
	srv := start(t, Config{OnText: func(_ *Session, m *teltonika.Message) {
		c := *m
		c.Payload = append([]byte(nil), m.Payload...)
		texts <- c
	}})
	conn := login(t, srv)
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec12, Type: teltonika.TypeResponse, Payload: []byte("hello"),
	}))
	send(t, conn, teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec13, Type: teltonika.TypeResponse, Timestamp: 1700000000, Payload: []byte("tacho"),
	}))
	m := wait(t, texts)
	if m.Codec != teltonika.Codec12 || m.Type != teltonika.TypeResponse || string(m.Payload) != "hello" {
		t.Fatalf("first text = %+v", m)
	}
	m = wait(t, texts)
	if m.Codec != teltonika.Codec13 || m.Timestamp != 1700000000 || string(m.Payload) != "tacho" {
		t.Fatalf("second text = %+v", m)
	}
}

func TestCommandAfterDisconnect(t *testing.T) {
	opened := make(chan *Session, 1)
	gone := make(chan struct{}, 1)
	srv := start(t, Config{
		OnOpen:  func(s *Session) { opened <- s },
		OnClose: func(*Session, error) { gone <- struct{}{} },
	})
	conn := login(t, srv)
	sess := wait(t, opened)
	_ = conn.Close()
	wait(t, gone)
	if _, err := sess.Command(context.Background(), "x"); !errors.Is(err, ErrClosed) {
		t.Fatalf("Command err = %v", err)
	}
}
