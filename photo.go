package teltonika

import "encoding/binary"

const (
	PhotoHeader = 0x01 // subtype: the still's id and size
	PhotoData   = 0x02 // subtype: one chunk of it
)

// DecodePhoto reads a Codec 12 type 0x0D message into c and returns its subtype.
func DecodePhoto(c *PhotoChunk, m *Message) (subtype uint8, err error) {
	if m.Codec != Codec12 || m.Type != TypePhoto {
		return 0, ErrCodec
	}
	p := m.Payload
	if len(p) == 0 {
		return 0, ErrShort
	}
	subtype = p[0]
	switch subtype {
	case PhotoHeader:
		if len(p) != 9 {
			return 0, ErrLength
		}
		id := binary.BigEndian.Uint32(p[1:5])
		size := int32(binary.BigEndian.Uint32(p[5:9]))
		if size < 0 {
			return 0, ErrLength
		}
		*c = PhotoChunk{ID: id, Size: size}
	case PhotoData:
		if len(p) < 11 {
			return 0, ErrShort
		}
		n := int(binary.BigEndian.Uint16(p[9:11]))
		if len(p) != 11+n {
			return 0, ErrLength
		}
		offset := int32(binary.BigEndian.Uint32(p[5:9]))
		if offset < 0 {
			return 0, ErrLength
		}
		*c = PhotoChunk{
			ID:     binary.BigEndian.Uint32(p[1:5]),
			Offset: offset,
			Data:   p[11:],
		}
	default:
		return 0, ErrCodec
	}
	return subtype, nil
}

// AppendPhotoRequest appends the request for size bytes of photo id from offset, as a
// whole TCP packet.
func AppendPhotoRequest(dst []byte, id uint32, offset int32, size uint16) []byte {
	var p [11]byte
	p[0] = PhotoData
	binary.BigEndian.PutUint32(p[1:5], id)
	binary.BigEndian.PutUint32(p[5:9], uint32(offset))
	binary.BigEndian.PutUint16(p[9:11], size)
	return AppendMessage(dst, &Message{Codec: Codec12, Type: TypePhoto, Payload: p[:]})
}
