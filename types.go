package teltonika

import "errors"

// Codec IDs, the byte after the data length.
const (
	Codec7  = 0x07
	Codec8  = 0x08
	Codec8E = 0x8E
	Codec12 = 0x0C
	Codec13 = 0x0D
	Codec14 = 0x0E
	Codec15 = 0x0F
	Codec16 = 0x10
)

// Message types of the GPRS codecs. Codec 15's type is set in the device's RS232
// settings, so Message.Type is kept raw and none of these is required on decode.
const (
	TypeCommand  = 0x05
	TypeResponse = 0x06
	TypePhoto    = 0x0D
	TypeNACK     = 0x11
)

var (
	ErrShort    = errors.New("teltonika: packet shorter than its layout")
	ErrPreamble = errors.New("teltonika: preamble is not four zero bytes")
	ErrLength   = errors.New("teltonika: declared length disagrees with the bytes")
	ErrTooBig   = errors.New("teltonika: packet past the configured limit")
	ErrCRC      = errors.New("teltonika: CRC mismatch")
	ErrCodec    = errors.New("teltonika: codec not handled here")
	ErrCount    = errors.New("teltonika: record counts at head and tail disagree")
	ErrIMEI     = errors.New("teltonika: IMEI is not 15 or 16 ASCII digits")
)

// GPS is the GPS element as sent: coordinates in degrees × 10⁷, altitude in metres,
// angle in degrees from north, speed in km/h.
type GPS struct {
	Longitude  int32
	Latitude   int32
	Altitude   int16
	Angle      uint16
	Satellites uint8
	Speed      uint16
}

// Cell is the GSM cell a Codec 7 record reports; zero in every other codec.
type Cell struct {
	LAC      uint16
	ID       uint16
	Signal   uint8
	Operator uint32
}

// IO is one fixed-width IO element. Width is 1, 2, 4 or 8, the group it came in; the
// value is not sign-extended, because only the ID table knows whether it is signed.
type IO struct {
	ID    uint16
	Width uint8
	Value uint64
}

// NX is one variable-length IO element: Codec 8 Extended's NX group, or the 16-byte
// group when Decoder.Group16 is on. Value aliases the packet.
type NX struct {
	ID    uint16
	Value []byte
}

// Record is one AVL record.
type Record struct {
	Timestamp  uint64 // UTC milliseconds since 1970
	Priority   uint8  // 0 low, 1 high, 2 panic
	GPS        GPS
	Cell       Cell   // Codec 7 only
	EventID    uint16 // the IO that caused the record, 0 for a periodic one
	Generation uint8  // Codec 16 only
	IOs        []IO
	NXs        []NX
}

// AVL is one AVL data packet. Decoding into an AVL reuses Records and each record's
// IOs and NXs, so a caller that keeps one per connection allocates nothing once the
// slices have grown to the shape the device sends.
type AVL struct {
	Codec   uint8
	Records []Record
}

// Decoder holds the switches a firmware family may need. The zero value reads the
// wire as the wiki documents it.
type Decoder struct {
	// Group16 reads a group of 16-byte values after N8, as Traccar's
	// teltonika.extended setting does; some firmware sends it on Codec 8.
	Group16 bool
}

// Message is a Codec 12, 13, 14 or 15 packet. Payload aliases the packet.
type Message struct {
	Codec     uint8
	Type      uint8
	Timestamp uint32  // Codec 13 and 15, seconds since 1970
	IMEI      [8]byte // Codec 14 and 15, BCD as on the wire
	Payload   []byte
}

// PhotoChunk is a camera still's header or one of its chunks, sent over Codec 12 type
// 0x0D. A header sets ID and Size; a chunk sets ID, Offset and Data, which aliases the
// packet.
type PhotoChunk struct {
	ID     uint32
	Size   int32
	Offset int32
	Data   []byte
}
