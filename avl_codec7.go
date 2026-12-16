package teltonika

import (
	"math"
)

func (d Decoder) decodeCodec7(dst *AVL, data []byte) error {
	c := avlCursor{b: data, i: 1}
	head, err := c.uint(1)
	if err != nil {
		return err
	}
	if int(head)*5 > c.remaining() {
		return ErrShort
	}
	dst.Codec = Codec7
	recs := dst.Records[:0]
	for n := 0; n < int(head); n++ {
		if n < cap(recs) {
			recs = recs[:n+1]
		} else {
			recs = append(recs, Record{})
		}
		r := &recs[n]
		*r = Record{IOs: r.IOs[:0], NXs: r.NXs[:0]}
		if err := d.decodeCodec7Record(&c, r); err != nil {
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

func (d Decoder) decodeCodec7Record(c *avlCursor, r *Record) error {
	t, err := c.uint(4)
	if err != nil {
		return err
	}
	r.Priority = uint8(t >> 30)
	// Seconds since 2007-01-01 UTC, stored as Unix milliseconds.
	r.Timestamp = (uint64(t&0x3FFFFFFF) + 1167609600) * 1000
	global, err := c.uint(1)
	if err != nil {
		return err
	}
	havePos := false
	if global&1 != 0 {
		loc, err := c.uint(1)
		if err != nil {
			return err
		}
		if loc&1 != 0 {
			// Latitude is sent first, unlike the Codec 8 element.
			lat, err := c.uint(4)
			if err != nil {
				return err
			}
			lon, err := c.uint(4)
			if err != nil {
				return err
			}
			r.GPS.Latitude = int32(math.Round(float64(math.Float32frombits(uint32(lat))) * 1e7))
			r.GPS.Longitude = int32(math.Round(float64(math.Float32frombits(uint32(lon))) * 1e7))
			havePos = true
		}
		widths := [8]int{0, 2, 1, 1, 1, 4, 1, 4}
		for bit := 1; bit < 8; bit++ {
			if loc&(1<<bit) == 0 {
				continue
			}
			v, err := c.uint(widths[bit])
			if err != nil {
				return err
			}
			switch bit {
			case 1:
				r.GPS.Altitude = int16(uint16(v))
			case 2:
				r.GPS.Angle = uint16(v) * 360 / 256
			case 3:
				r.GPS.Speed = uint16(v)
			case 4:
				r.GPS.Satellites = uint8(v)
			case 5:
				r.Cell.LAC = uint16(v >> 16)
				r.Cell.ID = uint16(v)
			case 6:
				r.Cell.Signal = uint8(v)
			case 7:
				r.Cell.Operator = uint32(v)
			}
		}
	}
	if !havePos {
		r.GPS.Latitude = math.MaxInt32
		r.GPS.Longitude = math.MaxInt32
	}
	group := avlCodec{countW: 1, idW: 1}
	if global&2 != 0 {
		if err := c.decodeGroup(group, 1, r); err != nil {
			return err
		}
	}
	if global&4 != 0 {
		if err := c.decodeGroup(group, 2, r); err != nil {
			return err
		}
	}
	if global&8 != 0 {
		if err := c.decodeGroup(group, 4, r); err != nil {
			return err
		}
	}
	return nil
}
