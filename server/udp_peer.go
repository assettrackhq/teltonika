package server

import (
	"net"
	"os"
	"sync"
	"time"

	"github.com/assettrackhq/teltonika"
)

// udpQueue is how many datagrams wait for a busy session; past it they are dropped and
// the device sends them again.
const udpQueue = 8

// udpPeer is one address on the server's UDP socket, as a session's link.
type udpPeer struct {
	pc   net.PacketConn
	addr net.Addr
	key  string
	in   chan []byte
	gone chan struct{}
	once sync.Once

	pid uint16 // ids of the datagram being answered; the session's goroutine only
	aid uint8
}

func (p *udpPeer) Write(b []byte) (int, error) {
	select {
	case <-p.gone:
		return 0, net.ErrClosed
	default:
	}
	return p.pc.WriteTo(b, p.addr)
}

// SetWriteDeadline does nothing: the socket is every peer's, and a datagram is sent
// without waiting for the device.
func (p *udpPeer) SetWriteDeadline(time.Time) error { return nil }

func (p *udpPeer) RemoteAddr() net.Addr { return p.addr }

func (p *udpPeer) Close() error {
	p.once.Do(func() { close(p.gone) })
	return nil
}

// deliver copies d, which the socket's buffer will overwrite, onto the session's queue.
func (p *udpPeer) deliver(d []byte) {
	select {
	case p.in <- append([]byte(nil), d...):
	default:
	}
}

// runUDP joins the session and answers its datagrams until it is closed or has heard
// nothing for Config.ReadTimeout.
func (s *Session) runUDP() error {
	cfg := s.srv.cfg
	s.amu.Lock()
	s.joined = true
	s.srv.join(s)
	if cfg.OnOpen != nil {
		cfg.OnOpen(s)
	}
	s.amu.Unlock()
	idle := time.NewTimer(cfg.ReadTimeout)
	defer idle.Stop()
	for {
		select {
		case d := <-s.udp.in:
			if err := s.datagram(d); err != nil {
				return err
			}
			idle.Reset(cfg.ReadTimeout)
		case <-s.udp.gone:
			return net.ErrClosed
		case <-idle.C:
			return os.ErrDeadlineExceeded
		}
	}
}

// datagram answers one datagram. A TCP-shaped one is answered as over TCP, except that
// its AVL acknowledgement is the UDP one with both ids zero, as Traccar answers it.
func (s *Session) datagram(d []byte) error {
	p := s.udp
	if tcpShaped(d) {
		p.pid, p.aid = 0, 0
		kind, pkt, rest, err := teltonika.Split(d, s.srv.cfg.MaxPacket)
		if err == nil && (kind != teltonika.KindData || len(rest) != 0) {
			err = ErrUnexpected
		}
		if err != nil {
			s.bad(d, err)
			return nil
		}
		return s.handle(kind, pkt)
	}
	var h teltonika.UDPHeader
	data, err := teltonika.SplitUDP(&h, d)
	if err != nil {
		s.bad(d, err)
		return nil
	}
	p.pid, p.aid = h.PacketID, h.AVLPacketID
	return s.data(d, data)
}
