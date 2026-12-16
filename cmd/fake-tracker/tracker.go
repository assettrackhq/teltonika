package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// tracker is one device connection. The reader goroutine owns reads; writes from it and
// from send share wmu, because a command answer can go out while a packet waits for its
// acknowledgement.
type tracker struct {
	conn   net.Conn
	imei   string
	answer string
	out    io.Writer

	wmu  sync.Mutex
	acks chan uint32
	done chan error
}

func dial(addr, imei, answer string, out io.Writer) (*tracker, error) {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	t := &tracker{conn: conn, imei: imei, answer: answer, out: out, acks: make(chan uint32, 1), done: make(chan error, 1)}
	if err := t.login(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	go func() { t.done <- t.read() }()
	return t, nil
}

func (t *tracker) close() error { return t.conn.Close() }

// login sends the IMEI packet and reads the one-byte verdict.
func (t *tracker) login() error {
	pkt := append([]byte{0, byte(len(t.imei))}, t.imei...)
	if err := t.write(pkt); err != nil {
		return err
	}
	verdict := make([]byte, 1)
	_ = t.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.ReadFull(t.conn, verdict); err != nil {
		return fmt.Errorf("waiting for the IMEI verdict: %w", err)
	}
	_ = t.conn.SetReadDeadline(time.Time{})
	if verdict[0] != 0x01 {
		return fmt.Errorf("IMEI %s refused", t.imei)
	}
	fmt.Fprintf(t.out, "logged in as %s\n", t.imei)
	return nil
}

var errNoAck = errors.New("no acknowledgement")

// send writes an AVL packet and waits for its acknowledgement, sending it again up to
// tries times in all.
func (t *tracker) send(pkt []byte, wait time.Duration, tries int) error {
	want := uint32(pkt[9]) // the record count right after the codec byte
	// An acknowledgement left over from the last packet's resend belongs to that packet.
	select {
	case <-t.acks:
	default:
	}
	for try := 1; try <= tries; try++ {
		if try > 1 {
			fmt.Fprintf(t.out, "resend, try %d\n", try)
		}
		if err := t.write(pkt); err != nil {
			return err
		}
		select {
		case n := <-t.acks:
			if n != want {
				return fmt.Errorf("acknowledged %d records of %d", n, want)
			}
			fmt.Fprintf(t.out, "ack %d\n", n)
			return nil
		case err := <-t.done:
			return fmt.Errorf("connection closed: %w", err)
		case <-time.After(wait):
		}
	}
	return errNoAck
}

func (t *tracker) write(b []byte) error {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	_ = t.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := t.conn.Write(b)
	return err
}
