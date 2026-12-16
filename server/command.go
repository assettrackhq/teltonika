package server

import (
	"context"
	"errors"
	"time"

	"github.com/assettrackhq/teltonika"
)

var (
	// ErrClosed is a command on a connection that closed before it was answered.
	ErrClosed = errors.New("teltonika/server: connection closed")
	// ErrWrongIMEI is a Codec 14 command the device refused: the IMEI is not its own.
	ErrWrongIMEI = errors.New("teltonika/server: command addressed to another IMEI")
)

type pending struct {
	codec uint8
	reply chan teltonika.Message // capacity 1; Payload is a copy
	late  *time.Timer            // set once the caller gave up; guarded by Session.cmu
}

// Command sends text as a Codec 12 command and returns the device's answer. It waits for
// the connection to be free: one command is in flight per connection, and none is written
// while an AVL packet awaits its acknowledgement. The answer carries no id, so after ctx
// ends the next command waits until the late answer has been dropped; if none arrives
// within Config.LateAnswer the connection is closed. Callbacks run on the goroutine that
// reads the answer, so a callback must not wait for Command.
func (s *Session) Command(ctx context.Context, text string) (string, error) {
	return s.command(ctx, teltonika.Codec12, text)
}

// CommandIMEI is Command over Codec 14, which carries the session's IMEI; a device whose
// IMEI differs answers with a nACK, returned as ErrWrongIMEI.
func (s *Session) CommandIMEI(ctx context.Context, text string) (string, error) {
	return s.command(ctx, teltonika.Codec14, text)
}

func (s *Session) command(ctx context.Context, codec uint8, text string) (string, error) {
	select {
	case s.slot <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-s.done:
		return "", ErrClosed
	}
	select {
	case <-s.done:
		<-s.slot
		return "", ErrClosed
	default:
	}
	m := teltonika.Message{Codec: codec, Type: teltonika.TypeCommand, Payload: []byte(text)}
	if codec == teltonika.Codec14 {
		imei, err := teltonika.PackIMEI(s.imei)
		if err != nil {
			<-s.slot
			return "", err
		}
		m.IMEI = imei
	}
	p := &pending{codec: codec, reply: make(chan teltonika.Message, 1)}
	s.cmu.Lock()
	s.pending = p
	s.cmu.Unlock()

	s.amu.Lock()
	err := s.write(func(b []byte) []byte { return teltonika.AppendMessage(b, &m) })
	s.amu.Unlock()
	if err != nil {
		s.cmu.Lock()
		s.pending = nil
		s.cmu.Unlock()
		<-s.slot
		return "", err
	}

	select {
	case r := <-p.reply:
		<-s.slot
		return answer(r)
	case <-s.done:
		return "", ErrClosed
	case <-ctx.Done():
	}
	s.cmu.Lock()
	if s.pending == p {
		p.late = time.AfterFunc(s.srv.cfg.LateAnswer, func() { _ = s.Close() })
		s.cmu.Unlock()
		return "", ctx.Err()
	}
	s.cmu.Unlock()
	r := <-p.reply
	<-s.slot
	return answer(r)
}

func answer(r teltonika.Message) (string, error) {
	if r.Codec == teltonika.Codec14 && r.Type == teltonika.TypeNACK {
		return "", ErrWrongIMEI
	}
	return string(r.Payload), nil
}

// message routes a Codec 12 to 15 packet: to the command waiting for it, to nowhere when
// that command already gave up, or to OnText.
func (s *Session) message(pkt, data []byte) {
	var m teltonika.Message
	if err := teltonika.DecodeMessage(&m, data); err != nil {
		s.bad(pkt, err)
		return
	}
	if m.Codec == teltonika.Codec12 && m.Type == teltonika.TypePhoto && s.srv.cfg.OnPhotoChunk != nil {
		s.photo(pkt, &m)
		return
	}
	if (m.Codec == teltonika.Codec12 && m.Type != teltonika.TypePhoto) || m.Codec == teltonika.Codec14 {
		s.cmu.Lock()
		p := s.pending
		if p != nil && p.codec == m.Codec {
			s.pending = nil
			late := p.late != nil
			if late {
				p.late.Stop()
			}
			s.cmu.Unlock()
			if late {
				<-s.slot
				return
			}
			m.Payload = append([]byte(nil), m.Payload...)
			p.reply <- m
			return
		}
		s.cmu.Unlock()
	}
	if fn := s.srv.cfg.OnText; fn != nil {
		fn(s, &m)
	}
}
