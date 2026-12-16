package teltonika

import (
	"encoding/binary"
	"fmt"
)

// extras is how many bytes of a message's inner size are timestamp and IMEI, not payload.
func extras(codec uint8) (n uint32, ok bool) {
	switch codec {
	case Codec12:
		return 0, true
	case Codec13:
		return 4, true
	case Codec14:
		return 8, true
	case Codec15:
		return 12, true
	}
	return 0, false
}

// DecodeMessage reads a Codec 12, 13, 14 or 15 data field into m. m.Payload aliases data.
// The type byte is kept as sent and never refused, and the two quantity bytes are not
// compared: the wiki calls them ignored.
func DecodeMessage(m *Message, data []byte) error {
	if len(data) < 8 {
		return ErrShort
	}
	codec := data[0]
	extra, ok := extras(codec)
	if !ok {
		return ErrCodec
	}
	size := binary.BigEndian.Uint32(data[3:7])
	if size < extra {
		return ErrLength
	}
	if uint64(len(data)) != 8+uint64(size) {
		return ErrLength
	}
	*m = Message{Codec: codec, Type: data[2]}
	body := data[7 : 7+size]
	if codec == Codec13 || codec == Codec15 {
		m.Timestamp = binary.BigEndian.Uint32(body)
		body = body[4:]
	}
	if codec == Codec14 || codec == Codec15 {
		copy(m.IMEI[:], body[:8])
		body = body[8:]
	}
	m.Payload = body
	return nil
}

// AppendMessage appends m as a whole TCP packet: preamble, length, data field with both
// quantities 1, and CRC. It panics on a codec outside 12 to 15, which is a programming
// error rather than something a device sent.
func AppendMessage(dst []byte, m *Message) []byte {
	extra, ok := extras(m.Codec)
	if !ok {
		panic(fmt.Sprintf("teltonika: AppendMessage with codec 0x%02X", m.Codec))
	}
	start := len(dst)
	dst = append(dst, 0, 0, 0, 0, 0, 0, 0, 0, m.Codec, 1, m.Type)
	dst = binary.BigEndian.AppendUint32(dst, uint32(len(m.Payload))+extra)
	if m.Codec == Codec13 || m.Codec == Codec15 {
		dst = binary.BigEndian.AppendUint32(dst, m.Timestamp)
	}
	if m.Codec == Codec14 || m.Codec == Codec15 {
		dst = append(dst, m.IMEI[:]...)
	}
	dst = append(dst, m.Payload...)
	dst = append(dst, 1)
	data := dst[start+8:]
	binary.BigEndian.PutUint32(dst[start+4:], uint32(len(data)))
	return binary.BigEndian.AppendUint32(dst, uint32(CRC16(data)))
}

// PackIMEI writes a 15- or 16-digit IMEI as the 8 BCD bytes Codec 14 and 15 carry,
// left-padded with a zero digit.
func PackIMEI(imei string) ([8]byte, error) {
	var b [8]byte
	if len(imei) != 15 && len(imei) != 16 {
		return b, ErrIMEI
	}
	digits := make([]byte, 0, 16)
	if len(imei) == 15 {
		digits = append(digits, 0)
	}
	for i := 0; i < len(imei); i++ {
		c := imei[i]
		if c < '0' || c > '9' {
			return b, ErrIMEI
		}
		digits = append(digits, c-'0')
	}
	for i := range b {
		b[i] = digits[2*i]<<4 | digits[2*i+1]
	}
	return b, nil
}

// UnpackIMEI reads 8 BCD bytes back to digits, with leading zeros dropped.
func UnpackIMEI(b [8]byte) (string, error) {
	var out [16]byte
	for i, c := range b {
		hi, lo := c>>4, c&0x0F
		if hi > 9 || lo > 9 {
			return "", ErrIMEI
		}
		out[2*i], out[2*i+1] = '0'+hi, '0'+lo
	}
	s := out[:]
	for len(s) > 1 && s[0] == '0' {
		s = s[1:]
	}
	return string(s), nil
}
