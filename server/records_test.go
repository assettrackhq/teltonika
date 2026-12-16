package server

import (
	"errors"
	"testing"

	"github.com/assettrackhq/teltonika"
)

func TestAVLAcknowledgedWithCount(t *testing.T) {
	seen := make(chan int, 4)
	srv := start(t, Config{OnAVL: func(_ *Session, p *teltonika.AVL) error {
		seen <- len(p.Records)
		return nil
	}})
	conn := login(t, srv)
	for _, v := range []struct {
		name string
		n    byte
	}{{"codec8-tcp3", 2}, {"codec8-tcp1", 1}, {"codec8e-tcp", 1}, {"codec16-tcp", 2}} {
		send(t, conn, vector(t, v.name))
		expect(t, conn, ack(v.n))
		if got := wait(t, seen); got != int(v.n) {
			t.Fatalf("%s: OnAVL saw %d records", v.name, got)
		}
	}
}

func TestAVLRefusedIsNotAcknowledged(t *testing.T) {
	refuse := true
	srv := start(t, Config{OnAVL: func(*Session, *teltonika.AVL) error {
		if refuse {
			refuse = false
			return errors.New("storage down")
		}
		return nil
	}})
	conn := login(t, srv)
	send(t, conn, vector(t, "codec8-tcp1"))
	silent(t, conn)
	send(t, conn, vector(t, "codec8-tcp1"))
	expect(t, conn, ack(1))
}

func TestBadPacketsGetNoAnswer(t *testing.T) {
	broken := vector(t, "codec8-tcp1")
	broken[len(broken)-1] ^= 0xFF
	cases := []struct {
		name string
		pkt  []byte
		want error
	}{
		{"crc", broken, teltonika.ErrCRC},
		{"codec", teltonika.AppendData(nil, []byte{0x11, 0x01, 0x05, 0, 0, 0, 0}), teltonika.ErrCodec},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := make(chan error, 1)
			srv := start(t, Config{OnBadPacket: func(_ *Session, _ []byte, err error) { bad <- err }})
			conn := login(t, srv)
			send(t, conn, tc.pkt)
			if err := wait(t, bad); !errors.Is(err, tc.want) {
				t.Fatalf("err %v, want %v", err, tc.want)
			}
			silent(t, conn)
			send(t, conn, vector(t, "codec8-tcp1"))
			expect(t, conn, ack(1))
		})
	}
}

func TestKeepAliveGetsNoAnswer(t *testing.T) {
	conn := login(t, start(t, Config{}))
	send(t, conn, []byte{0xFF})
	silent(t, conn)
	send(t, conn, vector(t, "codec8-tcp1"))
	expect(t, conn, ack(1))
}

func TestPacketsAcrossAndWithinWrites(t *testing.T) {
	conn := login(t, start(t, Config{}))
	for _, b := range vector(t, "codec8-tcp1") {
		send(t, conn, []byte{b})
	}
	expect(t, conn, ack(1))
	silent(t, conn)

	two := append(vector(t, "codec8-tcp1"), vector(t, "codec8-tcp3")...)
	send(t, conn, two)
	expect(t, conn, append(ack(1), ack(2)...))
}
