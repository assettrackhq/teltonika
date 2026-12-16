package server

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"
)

// Server accepts tracker connections and keeps a session per accepted IMEI.
type Server struct {
	cfg Config

	mu       sync.Mutex
	listener net.Listener
	packet   net.PacketConn
	conns    map[*Session]struct{} // every open connection, before and after the handshake
	sessions map[string]*Session   // accepted IMEIs only
	peers    map[string]*Session   // UDP sessions by remote address
	closed   bool
	wg       sync.WaitGroup
}

// New returns a server for cfg; nothing listens until ListenAndServe or Serve.
func New(cfg Config) *Server {
	return &Server{
		cfg:      cfg.withDefaults(),
		conns:    map[*Session]struct{}{},
		sessions: map[string]*Session{},
		peers:    map[string]*Session{},
	}
}

// ListenAndServe listens on Config.TCP and serves until Shutdown or Close.
func (s *Server) ListenAndServe() error {
	l, err := net.Listen("tcp", s.cfg.TCP)
	if err != nil {
		return err
	}
	return s.Serve(l)
}

// Serve takes ownership of l and serves connections from it. It returns nil once the
// server is shut down and net.ErrClosed when l is closed by someone else; any other
// accept error is logged and retried.
func (s *Server) Serve(l net.Listener) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = l.Close()
		return net.ErrClosed
	}
	s.listener = l
	s.mu.Unlock()
	var pause time.Duration
	for {
		conn, err := l.Accept()
		if err != nil {
			if s.isClosed() {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			// Any other error, EMFILE among them, may pass: stopping here would leave every
			// tracker unserved until a restart. The pause grows as net/http's does.
			pause = min(max(2*pause, 5*time.Millisecond), time.Second)
			s.cfg.Logger.Warn("teltonika: accept failed", "err", err, "retry", pause)
			time.Sleep(pause)
			continue
		}
		pause = 0
		if sess := s.track(conn); sess != nil {
			go s.serve(sess, conn)
		}
	}
}

func (s *Server) serve(sess *Session, conn net.Conn) {
	defer s.wg.Done()
	s.finish(sess, sess.run(conn))
}

// finish ends a session once its goroutine has stopped reading.
func (s *Server) finish(sess *Session, err error) {
	_ = sess.link.Close()
	sess.cmu.Lock()
	if p := sess.pending; p != nil && p.late != nil {
		p.late.Stop()
	}
	sess.cmu.Unlock()
	close(sess.done)
	s.untrack(sess)
	if sess.joined && s.cfg.OnClose != nil {
		s.cfg.OnClose(sess, err)
	}
}

// Addr is the address Serve listens on, or nil before it starts.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

// Shutdown stops accepting, closes every connection and waits for their callbacks to
// finish, or for ctx to end.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.Close()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops accepting, closes the UDP socket and every connection without waiting for
// them.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	l, pc := s.listener, s.packet
	open := make([]*Session, 0, len(s.conns))
	for sess := range s.conns {
		open = append(open, sess)
	}
	s.mu.Unlock()
	for _, sess := range open {
		_ = sess.Close()
	}
	var err error
	if pc != nil {
		err = pc.Close()
	}
	if l != nil {
		err = errors.Join(l.Close(), err)
	}
	return err
}

func (s *Server) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}
