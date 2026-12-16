package teltonika

import (
	"encoding/binary"
	"math"
)

type avlCursor struct {
	b []byte
	i int
}

func (c *avlCursor) take(n int) ([]byte, error) {
	if n < 0 || n > len(c.b)-c.i {
		return nil, ErrShort
	}
	s := c.b[c.i : c.i+n]
	c.i += n
	return s, nil
}

func (c *avlCursor) uint(w int) (uint64, error) {
	s, err := c.take(w)
	if err != nil {
		return 0, err
	}
	switch w {
	case 1:
		return uint64(s[0]), nil
	case 2:
		return uint64(binary.BigEndian.Uint16(s)), nil
	case 4:
		return uint64(binary.BigEndian.Uint32(s)), nil
	case 8:
		return binary.BigEndian.Uint64(s), nil
	}
	return 0, ErrShort
}

func (c *avlCursor) remaining() int {
	return len(c.b) - c.i
}

type avlCodec struct {
	eventW int
	totalW int
	countW int
	idW    int
	nx     bool
	gen    bool
	minRec int
}

func avlCodecFor(codec uint8) (avlCodec, bool) {
	var s avlCodec
	switch codec {
	case Codec8:
		s = avlCodec{eventW: 1, totalW: 1, countW: 1, idW: 1}
	case Codec8E:
		s = avlCodec{eventW: 2, totalW: 2, countW: 2, idW: 2, nx: true}
	case Codec16:
		s = avlCodec{eventW: 2, totalW: 1, countW: 1, idW: 2, gen: true}
	default:
		return s, false
	}
	s.minRec = 24 + s.eventW + s.totalW
	if s.gen {
		s.minRec++
	}
	return s, true
}

// Decode reads one AVL data field (codec byte through the trailing record count) into dst.
// It reuses dst's Records and each record's IOs and NXs backing arrays. On error dst may
// hold partial records.
func (d Decoder) Decode(dst *AVL, data []byte) error {
	if len(data) < 1 {
		return ErrShort
	}
	codec := data[0]
	if codec == Codec7 {
		return d.decodeCodec7(dst, data)
	}
	spec, ok := avlCodecFor(codec)
	if !ok {
		return ErrCodec
	}
	c := avlCursor{b: data, i: 1}
	head, err := c.uint(1)
	if err != nil {
		return err
	}
	if head > 0 && int(head)*spec.minRec > c.remaining() {
		return ErrShort
	}
	dst.Codec = codec
	recs := dst.Records[:0]
	for n := 0; n < int(head); n++ {
		if n < cap(recs) {
			recs = recs[:n+1]
		} else {
			recs = append(recs, Record{})
		}
		r := &recs[n]
		*r = Record{IOs: r.IOs[:0], NXs: r.NXs[:0]}
		if err := d.decodeRecord(&c, spec, r); err != nil {
			dst.Records = recs
			return err
		}
	}
	dst.Records = recs
	tail, err := c.uint(1)
	if err != nil {
		return err
	}
	if tail != head {
		return ErrCount
	}
	if c.remaining() != 0 {
		return ErrLength
	}
	return nil
}

func (d Decoder) decodeRecord(c *avlCursor, spec avlCodec, r *Record) error {
	ts, err := c.uint(8)
	if err != nil {
		return err
	}
	r.Timestamp = ts
	prio, err := c.uint(1)
	if err != nil {
		return err
	}
	r.Priority = uint8(prio)
	lon, err := c.uint(4)
	if err != nil {
		return err
	}
	r.GPS.Longitude = int32(uint32(lon))
	lat, err := c.uint(4)
	if err != nil {
		return err
	}
	r.GPS.Latitude = int32(uint32(lat))
	alt, err := c.uint(2)
	if err != nil {
		return err
	}
	r.GPS.Altitude = int16(uint16(alt))
	angle, err := c.uint(2)
	if err != nil {
		return err
	}
	r.GPS.Angle = uint16(angle)
	sats, err := c.uint(1)
	if err != nil {
		return err
	}
	r.GPS.Satellites = uint8(sats)
	speed, err := c.uint(2)
	if err != nil {
		return err
	}
	r.GPS.Speed = uint16(speed)
	ev, err := c.uint(spec.eventW)
	if err != nil {
		return err
	}
	r.EventID = uint16(ev)
	if spec.gen {
		gen, err := c.uint(1)
		if err != nil {
			return err
		}
		r.Generation = uint8(gen)
	}
	if _, err := c.uint(spec.totalW); err != nil {
		return err
	}
	for _, width := range [...]uint8{1, 2, 4, 8} {
		if err := c.decodeGroup(spec, width, r); err != nil {
			return err
		}
	}
	if d.Group16 {
		if err := c.decodeGroup16(spec, r); err != nil {
			return err
		}
	}
	if spec.nx {
		if err := c.decodeNX(r); err != nil {
			return err
		}
	}
	return nil
}

func (c *avlCursor) decodeGroup(spec avlCodec, width uint8, r *Record) error {
	count, err := c.uint(spec.countW)
	if err != nil {
		return err
	}
	if int(count)*(spec.idW+int(width)) > c.remaining() {
		return ErrShort
	}
	for n := 0; n < int(count); n++ {
		id, err := c.uint(spec.idW)
		if err != nil {
			return err
		}
		v, err := c.uint(int(width))
		if err != nil {
			return err
		}
		r.IOs = append(r.IOs, IO{ID: uint16(id), Width: width, Value: v})
	}
	return nil
}

func (c *avlCursor) decodeGroup16(spec avlCodec, r *Record) error {
	count, err := c.uint(spec.countW)
	if err != nil {
		return err
	}
	if int(count)*(spec.idW+16) > c.remaining() {
		return ErrShort
	}
	for n := 0; n < int(count); n++ {
		id, err := c.uint(spec.idW)
		if err != nil {
			return err
		}
		v, err := c.take(16)
		if err != nil {
			return err
		}
		r.NXs = append(r.NXs, NX{ID: uint16(id), Value: v})
	}
	return nil
}

func (c *avlCursor) decodeNX(r *Record) error {
	count, err := c.uint(2)
	if err != nil {
		return err
	}
	if int(count)*4 > c.remaining() {
		return ErrShort
	}
	for n := 0; n < int(count); n++ {
		id, err := c.uint(2)
		if err != nil {
			return err
		}
		length, err := c.uint(2)
		if err != nil {
			return err
		}
		v, err := c.take(int(length))
		if err != nil {
			return err
		}
		r.NXs = append(r.NXs, NX{ID: uint16(id), Value: v})
	}
	return nil
}

// Degrees returns the record's latitude and longitude in degrees.
func (r *Record) Degrees() (lat, lon float64) {
	return float64(r.GPS.Latitude) / 1e7, float64(r.GPS.Longitude) / 1e7
}

// IO returns the first fixed-width IO with the given ID, its width, and whether it exists.
func (r *Record) IO(id uint16) (v uint64, n int, ok bool) {
	for _, io := range r.IOs {
		if io.ID == id {
			return io.Value, int(io.Width), true
		}
	}
	return 0, 0, false
}

// NX returns the first variable-length IO with the given ID and whether it exists.
func (r *Record) NX(id uint16) ([]byte, bool) {
	for _, nx := range r.NXs {
		if nx.ID == id {
			return nx.Value, true
		}
	}
	return nil, false
}

// Valid reports whether the record has a satellite fix.
func (r *Record) Valid() bool {
	return r.GPS.Satellites > 0 && r.GPS.Latitude != math.MaxInt32
}
