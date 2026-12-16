package teltonika

import "encoding/binary"

// UDPHeader is the channel and AVL header that opens every UDP datagram. IMEI aliases
// the datagram.
type UDPHeader struct {
	PacketID    uint16
	AVLPacketID uint8
	IMEI        []byte
}

// SplitUDP reads the header of one datagram into h and returns the AVL data field after it.
func SplitUDP(h *UDPHeader, dgram []byte) (data []byte, err error) {
	if len(dgram) < 8 {
		return nil, ErrShort
	}
	if int(binary.BigEndian.Uint16(dgram)) != len(dgram)-2 {
		return nil, ErrLength
	}
	il := int(binary.BigEndian.Uint16(dgram[6:8]))
	if il == 0 || 8+il > len(dgram) {
		return nil, ErrLength
	}
	imei := dgram[8 : 8+il]
	for _, c := range imei {
		if c < '0' || c > '9' {
			return nil, ErrIMEI
		}
	}
	data = dgram[8+il:]
	if len(data) < 3 {
		return nil, ErrShort
	}
	h.PacketID = binary.BigEndian.Uint16(dgram[2:4])
	h.AVLPacketID = dgram[5]
	h.IMEI = imei
	return data, nil
}

// AppendUDPAck appends the answer to an AVL datagram: n records accepted.
func AppendUDPAck(dst []byte, packetID uint16, avlPacketID, n uint8) []byte {
	dst = append(dst, 0x00, 0x05)
	dst = binary.BigEndian.AppendUint16(dst, packetID)
	dst = append(dst, 0x01, avlPacketID, n)
	return dst
}
