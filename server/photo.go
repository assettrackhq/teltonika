package server

import "github.com/assettrackhq/teltonika"

type photo struct {
	id     uint32
	size   int32
	next   int32
	active bool
}

func (s *Session) photo(pkt []byte, m *teltonika.Message) {
	var c teltonika.PhotoChunk
	subtype, err := teltonika.DecodePhoto(&c, m)
	if err != nil {
		s.bad(pkt, err)
		return
	}
	if subtype == teltonika.PhotoHeader {
		s.shot = photo{id: c.ID, size: c.Size, active: true}
		if err := s.srv.cfg.OnPhotoChunk(s, &c); err != nil || c.Size == 0 {
			s.shot.active = false
			return
		}
		s.requestPhoto(c.ID, 0, min(int32(s.srv.cfg.PhotoChunk), c.Size))
		return
	}
	if !s.shot.active || c.ID != s.shot.id || c.Offset != s.shot.next {
		s.srv.cfg.Logger.Debug("teltonika: photo chunk out of order", "imei", s.imei, "id", c.ID, "offset", c.Offset)
		return
	}
	if err := s.srv.cfg.OnPhotoChunk(s, &c); err != nil {
		s.shot.active = false
		return
	}
	s.shot.next += int32(len(c.Data))
	if len(c.Data) == 0 || s.shot.next >= s.shot.size {
		s.shot.active = false
		return
	}
	s.requestPhoto(s.shot.id, s.shot.next, min(int32(s.srv.cfg.PhotoChunk), s.shot.size-s.shot.next))
}

func (s *Session) requestPhoto(id uint32, offset, n int32) {
	if err := s.write(func(b []byte) []byte {
		return teltonika.AppendPhotoRequest(b, id, offset, uint16(n))
	}); err != nil {
		s.srv.cfg.Logger.Debug("teltonika: photo request write failed", "imei", s.imei, "id", id, "offset", offset, "err", err)
	}
}
