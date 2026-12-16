package server

import "time"

// track registers a new connection or UDP peer, or closes it when the server is closed or full. The
// WaitGroup is added under the same lock that Close takes, so Shutdown never waits on a
// connection it did not close.
func (s *Server) track(l link) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || (s.cfg.MaxConns > 0 && len(s.conns) >= s.cfg.MaxConns) {
		_ = l.Close()
		return nil
	}
	sess := &Session{srv: s, link: l, since: time.Now(), wbuf: make([]byte, 0, 64), slot: make(chan struct{}, 1), done: make(chan struct{})}
	s.conns[sess] = struct{}{}
	s.wg.Add(1)
	return sess
}

func (s *Server) untrack(sess *Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.conns, sess)
	if s.sessions[sess.imei] == sess {
		delete(s.sessions, sess.imei)
	}
	if p := sess.udp; p != nil && s.peers[p.key] == sess {
		delete(s.peers, p.key)
	}
}

// join makes sess the session for its IMEI and closes the connection it replaces: a
// tracker that reconnects before its old link timed out is the same device.
func (s *Server) join(sess *Session) {
	s.mu.Lock()
	old := s.sessions[sess.imei]
	s.sessions[sess.imei] = sess
	s.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
}

// Session returns the open session for an IMEI.
func (s *Server) Session(imei string) (*Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[imei]
	return sess, ok
}
