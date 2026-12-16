package server

import (
	"net"

	"github.com/assettrackhq/teltonika"
)

// ListenAndServeUDP listens on Config.UDP and serves datagrams until Shutdown or Close.
func (s *Server) ListenAndServeUDP() error {
	pc, err := net.ListenPacket("udp", s.cfg.UDP)
	if err != nil {
		return err
	}
	return s.ServeUDP(pc)
}

// ServeUDP takes ownership of pc and serves the trackers that send to it. A datagram with
// an IMEI from an address no session holds for that IMEI is offered to Accept and, once
// accepted, starts a session for the address; every later datagram from it goes to that
// session. A datagram without an IMEI is taken only from an address a session holds.
// Accept runs on the goroutine that reads the socket, so it must not block. The source
// address of a datagram is not proven, so without Accept or Config.MaxConns anyone who
// can reach the port opens sessions, each held for Config.ReadTimeout. ServeUDP
// returns nil once the server is shut down, and the socket's error otherwise.
func (s *Server) ServeUDP(pc net.PacketConn) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = pc.Close()
		return net.ErrClosed
	}
	s.packet = pc
	s.mu.Unlock()
	buf := make([]byte, s.cfg.MaxPacket)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			if s.isClosed() {
				return nil
			}
			return err
		}
		if sess := s.peer(pc, addr, buf[:n]); sess != nil {
			sess.udp.deliver(buf[:n])
		}
	}
}

// peer returns the session a datagram from addr belongs to, starting one when the
// datagram names an IMEI the address has no session for; nil drops the datagram.
func (s *Server) peer(pc net.PacketConn, addr net.Addr, d []byte) *Session {
	key := addr.String()
	s.mu.Lock()
	sess := s.peers[key]
	s.mu.Unlock()
	var h teltonika.UDPHeader
	if tcpShaped(d) {
		return sess
	}
	if _, err := teltonika.SplitUDP(&h, d); err != nil {
		return sess // the session reports it as a bad packet
	}
	imei := string(h.IMEI)
	if sess != nil && sess.imei == imei {
		return sess
	}
	if s.cfg.Accept != nil && !s.cfg.Accept(imei, addr) {
		return nil
	}
	p := &udpPeer{pc: pc, addr: addr, key: key, in: make(chan []byte, udpQueue), gone: make(chan struct{})}
	sess = s.track(p)
	if sess == nil {
		return nil
	}
	sess.udp = p
	sess.imei = imei
	s.mu.Lock()
	old := s.peers[key]
	s.peers[key] = sess
	s.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	go s.serveUDP(sess)
	return sess
}

func (s *Server) serveUDP(sess *Session) {
	defer s.wg.Done()
	s.finish(sess, sess.runUDP())
}

// tcpShaped is a datagram that opens with the TCP preamble. A UDP datagram cannot: its
// first two bytes are its length, at least 8.
func tcpShaped(d []byte) bool {
	return len(d) >= 4 && d[0]|d[1]|d[2]|d[3] == 0
}

// UDPAddr is the address ServeUDP reads from, or nil before it starts.
func (s *Server) UDPAddr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.packet == nil {
		return nil
	}
	return s.packet.LocalAddr()
}
