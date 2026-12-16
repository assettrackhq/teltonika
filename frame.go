package teltonika

import "encoding/binary"

const defaultMax = 32 << 10

// Kind names the packet Split found at the front of a buffer.
type Kind uint8

const (
	KindNone      Kind = iota // buf does not hold a whole packet yet
	KindKeepAlive             // one 0xFF byte
	KindIMEI                  // u16 length + ASCII digits
	KindData                  // preamble, length, data field, CRC
)

// Split takes the next packet off the front of buf. rest is what follows it.
func Split(buf []byte, max int) (kind Kind, pkt, rest []byte, err error) {
	if max <= 0 {
		max = defaultMax
	}
	if len(buf) == 0 {
		return KindNone, nil, buf, nil
	}
	if buf[0] == 0xFF {
		return KindKeepAlive, buf[:1], buf[1:], nil
	}
	if len(buf) < 2 {
		return KindNone, nil, buf, nil
	}
	// A data packet opens with four zero bytes, so two non-zero ones are an IMEI length.
	if n := binary.BigEndian.Uint16(buf); n != 0 {
		size := int(n) + 2
		if size > max {
			return KindNone, nil, buf, ErrTooBig
		}
		if len(buf) < size {
			return KindNone, nil, buf, nil
		}
		return KindIMEI, buf[:size], buf[size:], nil
	}
	if len(buf) < 12 {
		return KindNone, nil, buf, nil
	}
	total := uint64(binary.BigEndian.Uint32(buf[4:8])) + 12
	if total > uint64(max) {
		return KindNone, nil, buf, ErrTooBig
	}
	if uint64(len(buf)) < total {
		return KindNone, nil, buf, nil
	}
	size := int(total)
	return KindData, buf[:size], buf[size:], nil
}

// IMEI returns the digits of an IMEI packet (as returned by Split with KindIMEI).
func IMEI(pkt []byte) (string, error) {
	if len(pkt) < 2 {
		return "", ErrShort
	}
	if int(binary.BigEndian.Uint16(pkt)) != len(pkt)-2 {
		return "", ErrLength
	}
	digits := pkt[2:]
	if !validIMEI(digits) {
		return "", ErrIMEI
	}
	return string(digits), nil
}

// validIMEI is 15 or 16 ASCII digits: an IMEI, or an IMEISV, the widths Codec 14 can carry.
func validIMEI[T string | []byte](imei T) bool {
	if len(imei) != 15 && len(imei) != 16 {
		return false
	}
	for i := 0; i < len(imei); i++ {
		if imei[i] < '0' || imei[i] > '9' {
			return false
		}
	}
	return true
}

// Data returns the data field of a data packet, after checking preamble, length and CRC.
func Data(pkt []byte) ([]byte, error) {
	if len(pkt) < 12 {
		return nil, ErrShort
	}
	if pkt[0] != 0 || pkt[1] != 0 || pkt[2] != 0 || pkt[3] != 0 {
		return nil, ErrPreamble
	}
	if uint64(binary.BigEndian.Uint32(pkt[4:8]))+12 != uint64(len(pkt)) {
		return nil, ErrLength
	}
	data := pkt[8 : len(pkt)-4]
	if len(data) < 3 {
		return nil, ErrShort
	}
	crc := binary.BigEndian.Uint32(pkt[len(pkt)-4:])
	if crc>>16 != 0 || uint16(crc) != CRC16(data) {
		return nil, ErrCRC
	}
	return data, nil
}

// AppendData appends a whole data packet around the data field.
func AppendData(dst, data []byte) []byte {
	dst = append(dst, 0, 0, 0, 0)
	dst = binary.BigEndian.AppendUint32(dst, uint32(len(data)))
	dst = append(dst, data...)
	return binary.BigEndian.AppendUint32(dst, uint32(CRC16(data)))
}

// AppendAck appends the TCP acknowledgement: the record count as a big-endian u32.
func AppendAck(dst []byte, n uint32) []byte {
	return binary.BigEndian.AppendUint32(dst, n)
}
