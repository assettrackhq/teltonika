package server

import (
	"net"
	"sync"
	"time"

	"github.com/assettrackhq/teltonika"
)

// Session is one tracker: a TCP connection, or the address its UDP datagrams come from.
type Session struct {
	// Data is the platform's. It is touched only from the callbacks, which all run on the
	// connection's goroutine.
	Data any

	srv    *Server
	link   link
	udp    *udpPeer // nil over TCP
	since  time.Time
	imei   string // set once, before the session is joined
	joined bool   // read and written on the connection's goroutine only

	avl  teltonika.AVL
	wmu  sync.Mutex
	wbuf []byte

	amu     sync.Mutex    // held from an AVL packet's arrival to its ack, and through the handshake
	slot    chan struct{} // capacity 1: the command in flight
	done    chan struct{} // closed when the connection's goroutine ends
	cmu     sync.Mutex
	pending *pending // guarded by cmu
	shot    photo    // the still being fetched; read goroutine only
}

// IMEI is the device's IMEI, empty before the handshake.
func (s *Session) IMEI() string { return s.imei }

// RemoteAddr is the device's address.
func (s *Session) RemoteAddr() net.Addr { return s.link.RemoteAddr() }

// Since is when the connection was accepted.
func (s *Session) Since() time.Time { return s.since }

// Close closes the connection; OnClose follows on the connection's goroutine.
func (s *Session) Close() error { return s.link.Close() }

// link is what a session writes to: a TCP connection, or one address on the UDP socket.
type link interface {
	Write([]byte) (int, error)
	SetWriteDeadline(time.Time) error
	RemoteAddr() net.Addr
	Close() error
}

// write sends what fill appends to the session's reused buffer.
func (s *Session) write(fill func([]byte) []byte) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.wbuf = fill(s.wbuf[:0])
	if err := s.link.SetWriteDeadline(time.Now().Add(s.srv.cfg.WriteTimeout)); err != nil {
		return err
	}
	_, err := s.link.Write(s.wbuf)
	return err
}
