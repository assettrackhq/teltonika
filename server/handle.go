package server

import (
	"errors"

	"github.com/assettrackhq/teltonika"
)

// ErrUnexpected is a packet that does not belong where it arrived: data before the IMEI,
// or a second IMEI on an accepted connection.
var ErrUnexpected = errors.New("teltonika/server: packet out of place")

var errRefused = errors.New("teltonika/server: IMEI refused")

// handle answers one packet. An error closes the connection.
func (s *Session) handle(kind teltonika.Kind, pkt []byte) error {
	switch kind {
	case teltonika.KindKeepAlive:
		return nil
	case teltonika.KindIMEI:
		if s.joined {
			s.bad(pkt, ErrUnexpected)
			return nil
		}
		return s.handshake(pkt)
	}
	if !s.joined {
		return ErrUnexpected
	}
	data, err := teltonika.Data(pkt)
	if err != nil {
		s.bad(pkt, err)
		return nil
	}
	return s.data(pkt, data)
}

// data answers one data field, whichever transport carried it.
func (s *Session) data(pkt, data []byte) error {
	switch data[0] {
	case teltonika.Codec7, teltonika.Codec8, teltonika.Codec8E, teltonika.Codec16:
		return s.records(pkt, data)
	case teltonika.Codec12, teltonika.Codec13, teltonika.Codec14, teltonika.Codec15:
		s.message(pkt, data)
		return nil
	}
	s.bad(pkt, teltonika.ErrCodec)
	return nil
}

// handshake answers the IMEI packet with 0x01 or 0x00. A refused device is closed at
// once rather than left to time out, so the slot is free for its next try.
func (s *Session) handshake(pkt []byte) error {
	s.amu.Lock()
	defer s.amu.Unlock()
	imei, err := teltonika.IMEI(pkt)
	if err != nil {
		return err
	}
	cfg := s.srv.cfg
	if cfg.Accept != nil && !cfg.Accept(imei, s.RemoteAddr()) {
		_ = s.write(func(b []byte) []byte { return append(b, 0x00) })
		return errRefused
	}
	s.imei = imei
	s.joined = true
	s.srv.join(s)
	if cfg.OnOpen != nil {
		cfg.OnOpen(s)
	}
	return s.write(func(b []byte) []byte { return append(b, 0x01) })
}

// records decodes an AVL packet and acknowledges it only after OnAVL accepts it; on any
// failure nothing is written, and the device sends the packet again.
func (s *Session) records(pkt, data []byte) error {
	s.amu.Lock()
	defer s.amu.Unlock()
	cfg := s.srv.cfg
	if err := cfg.Decoder.Decode(&s.avl, data); err != nil {
		s.bad(pkt, err)
		return nil
	}
	if cfg.OnAVL != nil {
		if err := cfg.OnAVL(s, &s.avl); err != nil {
			cfg.Logger.Debug("teltonika: records not acknowledged", "imei", s.imei, "err", err)
			return nil
		}
	}
	n := len(s.avl.Records)
	return s.write(func(b []byte) []byte {
		if p := s.udp; p != nil {
			return teltonika.AppendUDPAck(b, p.pid, p.aid, uint8(n))
		}
		return teltonika.AppendAck(b, uint32(n))
	})
}

func (s *Session) bad(pkt []byte, err error) {
	if fn := s.srv.cfg.OnBadPacket; fn != nil {
		fn(s, pkt, err)
	}
}
