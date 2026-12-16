package server

import (
	"net"
	"time"

	"github.com/assettrackhq/teltonika"
)

const readChunk = 4 << 10

// run reads packets until the connection fails, and returns why.
func (s *Session) run(conn net.Conn) error {
	cfg := s.srv.cfg
	buf := make([]byte, 0, readChunk)
	for {
		for {
			kind, pkt, rest, err := teltonika.Split(buf, cfg.MaxPacket)
			if err != nil {
				return err
			}
			if kind == teltonika.KindNone {
				break
			}
			if err := s.handle(kind, pkt); err != nil {
				return err
			}
			// pkt is done with, so the rest may move over it.
			buf = buf[:copy(buf, rest)]
		}
		buf = room(buf, cfg.MaxPacket+readChunk)
		if err := conn.SetReadDeadline(time.Now().Add(cfg.ReadTimeout)); err != nil {
			return err
		}
		n, err := conn.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if err != nil {
			return err
		}
	}
}

// room grows a full buffer, doubling up to limit. Split refuses a packet over MaxPacket,
// so a buffer of MaxPacket plus one read always has room for the packet in progress.
func room(buf []byte, limit int) []byte {
	if len(buf) < cap(buf) {
		return buf
	}
	grown := make([]byte, len(buf), min(2*cap(buf), limit))
	copy(grown, buf)
	return grown
}
