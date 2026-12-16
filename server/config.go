package server

import (
	"log/slog"
	"net"
	"time"

	"github.com/assettrackhq/teltonika"
)

const (
	// DefaultReadTimeout closes a connection that has sent nothing for this long. A parked
	// tracker can be quiet for minutes; flespi closes a silent link after the same 10 minutes.
	DefaultReadTimeout = 10 * time.Minute
	// DefaultWriteTimeout bounds every write to the device.
	DefaultWriteTimeout = 10 * time.Second
	// DefaultMaxPacket is the largest packet read, as Traccar's MAX_FRAME_LENGTH_LARGE.
	DefaultMaxPacket = 32 << 10
	// DefaultLateAnswer is how long a session waits for the answer to a timed-out command
	// before closing the connection; see Session.Command.
	DefaultLateAnswer = 60 * time.Second
	// DefaultPhotoChunk is how many bytes of a still each request asks for, as Traccar.
	DefaultPhotoChunk = 2048
)

// Config says where the server listens, how long it waits, and what it does with each
// connection. Zero durations and sizes take the defaults above.
type Config struct {
	TCP          string // address for ListenAndServe, e.g. ":5027"
	UDP          string // address for ListenAndServeUDP
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	MaxPacket    int
	MaxConns     int // 0 means no limit; a connection over the limit is closed at once
	Decoder      teltonika.Decoder
	Logger       *slog.Logger
	LateAnswer   time.Duration
	PhotoChunk   uint16 // bytes asked for per photo request

	Accept       func(imei string, addr net.Addr) bool       // nil accepts every IMEI
	OnOpen       func(*Session)                              // after Accept, before the device hears 0x01
	OnAVL        func(*Session, *teltonika.AVL) error        // nil → ACK; the AVL is valid only until it returns
	OnBadPacket  func(s *Session, raw []byte, err error)     // raw is valid only until it returns
	OnPhotoChunk func(*Session, *teltonika.PhotoChunk) error // header (Size set) and every chunk; Data is valid only until it returns; an error stops the still
	OnClose      func(*Session, error)                       // for every session OnOpen was called for
	OnText       func(*Session, *teltonika.Message)          // Codec 13 and 15, and a 12 or 14 no command waits for; m is valid only until it returns
}

func (c Config) withDefaults() Config {
	if c.ReadTimeout <= 0 {
		c.ReadTimeout = DefaultReadTimeout
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = DefaultWriteTimeout
	}
	if c.MaxPacket <= 0 {
		c.MaxPacket = DefaultMaxPacket
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	if c.LateAnswer <= 0 {
		c.LateAnswer = DefaultLateAnswer
	}
	if c.PhotoChunk == 0 {
		c.PhotoChunk = DefaultPhotoChunk
	}
	return c
}
