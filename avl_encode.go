package teltonika

import (
	"encoding/binary"
	"fmt"
)

// AppendAVL appends p as a whole TCP packet: preamble, length, the AVL data field in
// p.Codec, and CRC. It is the device's side of the wire, for simulators and tests.
//
// Values are written at the codec's widths, so an event ID or an IO ID past one byte is
// cut in Codec 8. It panics on a codec other than 8, 8 Extended or 16, an IO width other
// than 1, 2, 4 or 8, or NXs outside Codec 8 Extended: each is a caller's bug, not data.
func AppendAVL(dst []byte, p *AVL) []byte {
	spec, ok := avlCodecFor(p.Codec)
	if !ok {
		panic(fmt.Sprintf("teltonika: AppendAVL with codec 0x%02X", p.Codec))
	}
	start := len(dst)
	dst = append(dst, 0, 0, 0, 0, 0, 0, 0, 0, p.Codec, uint8(len(p.Records)))
	for i := range p.Records {
		dst = appendRecord(dst, spec, &p.Records[i])
	}
	dst = append(dst, uint8(len(p.Records)))
	data := dst[start+8:]
	binary.BigEndian.PutUint32(dst[start+4:], uint32(len(data)))
	return binary.BigEndian.AppendUint32(dst, uint32(CRC16(data)))
}

func appendRecord(dst []byte, spec avlCodec, r *Record) []byte {
	if len(r.NXs) > 0 && !spec.nx {
		panic("teltonika: AppendAVL with NXs outside Codec 8 Extended")
	}
	dst = binary.BigEndian.AppendUint64(dst, r.Timestamp)
	dst = append(dst, r.Priority)
	dst = binary.BigEndian.AppendUint32(dst, uint32(r.GPS.Longitude))
	dst = binary.BigEndian.AppendUint32(dst, uint32(r.GPS.Latitude))
	dst = binary.BigEndian.AppendUint16(dst, uint16(r.GPS.Altitude))
	dst = binary.BigEndian.AppendUint16(dst, r.GPS.Angle)
	dst = append(dst, r.GPS.Satellites)
	dst = binary.BigEndian.AppendUint16(dst, r.GPS.Speed)
	dst = appendUint(dst, spec.eventW, uint64(r.EventID))
	if spec.gen {
		dst = append(dst, r.Generation)
	}
	dst = appendUint(dst, spec.totalW, uint64(len(r.IOs)+len(r.NXs)))
	for _, width := range [...]uint8{1, 2, 4, 8} {
		dst = appendGroup(dst, spec, width, r.IOs)
	}
	if spec.nx {
		dst = binary.BigEndian.AppendUint16(dst, uint16(len(r.NXs)))
		for _, nx := range r.NXs {
			dst = binary.BigEndian.AppendUint16(dst, nx.ID)
			dst = binary.BigEndian.AppendUint16(dst, uint16(len(nx.Value)))
			dst = append(dst, nx.Value...)
		}
	}
	return dst
}

func appendGroup(dst []byte, spec avlCodec, width uint8, ios []IO) []byte {
	count := 0
	for _, io := range ios {
		switch io.Width {
		case width:
			count++
		case 1, 2, 4, 8:
		default:
			panic(fmt.Sprintf("teltonika: AppendAVL with IO %d of width %d", io.ID, io.Width))
		}
	}
	dst = appendUint(dst, spec.countW, uint64(count))
	for _, io := range ios {
		if io.Width == width {
			dst = appendUint(dst, spec.idW, uint64(io.ID))
			dst = appendUint(dst, int(width), io.Value)
		}
	}
	return dst
}

func appendUint(dst []byte, w int, v uint64) []byte {
	switch w {
	case 1:
		return append(dst, uint8(v))
	case 2:
		return binary.BigEndian.AppendUint16(dst, uint16(v))
	case 4:
		return binary.BigEndian.AppendUint32(dst, uint32(v))
	}
	return binary.BigEndian.AppendUint64(dst, v)
}
