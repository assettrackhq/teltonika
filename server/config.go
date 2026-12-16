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
)

// Config says where the server listens, how long it waits, and what it does with each
// connection. Zero durations and sizes take the defaults above.
type Config struct {
	TCP          string // address for ListenAndServe, e.g. ":5027"
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	MaxPacket    int
	MaxConns     int // 0 means no limit; a connection over the limit is closed at once
	Decoder      teltonika.Decoder
	Logger       *slog.Logger

	Accept      func(imei string, addr net.Addr) bool   // nil accepts every IMEI
	OnOpen      func(*Session)                          // after Accept, before the device hears 0x01
	OnAVL       func(*Session, *teltonika.AVL) error    // nil → ACK; the AVL is valid only until it returns
	OnBadPacket func(s *Session, raw []byte, err error) // raw is valid only until it returns
	OnClose     func(*Session, error)                   // for every session OnOpen was called for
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
	return c
}
