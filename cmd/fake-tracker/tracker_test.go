package main

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/assettrackhq/teltonika"
	"github.com/assettrackhq/teltonika/server"
)

const testIMEI = "356307042441013"

// syncBuffer collects the tracker's output, written from two goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func serve(t *testing.T, cfg server.Config) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(cfg)
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return l.Addr().String()
}

func TestRouteReachesServer(t *testing.T) {
	var mu sync.Mutex
	var got []teltonika.Record
	addr := serve(t, server.Config{OnAVL: func(_ *server.Session, p *teltonika.AVL) error {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, p.Records...)
		return nil
	}})
	tr, err := dial(addr, testIMEI, "OK", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.close()
	for _, pkt := range route(5, 2, time.Unix(1_700_000_000, 0)) {
		if err := tr.send(pkt, time.Second, 1); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 5 {
		t.Fatalf("server saw %d records, want 5", len(got))
	}
	if v, _, ok := got[4].IO(idIgnition); !ok || v != 1 {
		t.Fatal("ignition IO missing")
	}
	if got[4].GPS.Longitude-got[0].GPS.Longitude != 4*stepLon {
		t.Fatal("route does not move")
	}
}

func TestResendAfterRefusal(t *testing.T) {
	var calls int
	addr := serve(t, server.Config{OnAVL: func(*server.Session, *teltonika.AVL) error {
		calls++ // OnAVL runs on the one connection's goroutine
		if calls == 1 {
			return errors.New("storage down")
		}
		return nil
	}})
	out := &syncBuffer{}
	tr, err := dial(addr, testIMEI, "OK", out)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.close()
	if err := tr.send(route(1, 1, time.Now())[0], 200*time.Millisecond, 2); err != nil {
		t.Fatal(err)
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	if !bytes.Contains(out.b.Bytes(), []byte("resend, try 2")) {
		t.Fatalf("no resend in output:\n%s", out.b.String())
	}
}

func TestRefusedIMEI(t *testing.T) {
	addr := serve(t, server.Config{Accept: func(string, net.Addr) bool { return false }})
	if _, err := dial(addr, testIMEI, "OK", io.Discard); err == nil {
		t.Fatal("dial succeeded for a refused IMEI")
	}
}

// The server here is a bare listener, so the test owns both sides of the command.
func TestAnswersCommands(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	other, _ := teltonika.PackIMEI("352093081452251")
	mine, _ := teltonika.PackIMEI(testIMEI)
	cases := []struct {
		cmd  teltonika.Message
		want teltonika.Message
	}{
		{
			teltonika.Message{Codec: teltonika.Codec12, Type: teltonika.TypeCommand, Payload: []byte("getinfo")},
			teltonika.Message{Codec: teltonika.Codec12, Type: teltonika.TypeResponse, Payload: []byte("canned")},
		},
		{
			teltonika.Message{Codec: teltonika.Codec14, Type: teltonika.TypeCommand, IMEI: mine, Payload: []byte("getver")},
			teltonika.Message{Codec: teltonika.Codec14, Type: teltonika.TypeResponse, IMEI: mine, Payload: []byte("canned")},
		},
		{
			teltonika.Message{Codec: teltonika.Codec14, Type: teltonika.TypeCommand, IMEI: other, Payload: []byte("getver")},
			teltonika.Message{Codec: teltonika.Codec14, Type: teltonika.TypeNACK, IMEI: other, Payload: []byte{}},
		},
	}
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		_, _ = io.ReadFull(conn, make([]byte, 17))
		_, _ = conn.Write([]byte{0x01})
		accepted <- conn
	}()
	tr, err := dial(l.Addr().String(), testIMEI, "canned", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.close()
	conn := <-accepted
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 0, 256)
	for _, tc := range cases {
		if _, err := conn.Write(teltonika.AppendMessage(nil, &tc.cmd)); err != nil {
			t.Fatal(err)
		}
		head := make([]byte, 8)
		if _, err := io.ReadFull(conn, head); err != nil {
			t.Fatal(err)
		}
		rest := make([]byte, int(head[7])+4)
		if _, err := io.ReadFull(conn, rest); err != nil {
			t.Fatal(err)
		}
		data, err := teltonika.Data(append(head, rest...))
		if err != nil {
			t.Fatal(err)
		}
		var got teltonika.Message
		if err := teltonika.DecodeMessage(&got, data); err != nil {
			t.Fatal(err)
		}
		want := teltonika.AppendMessage(buf[:0], &tc.want)
		if !bytes.Equal(teltonika.AppendMessage(nil, &got), want) {
			t.Fatalf("%s: answered %+v, want %+v", tc.cmd.Payload, got, tc.want)
		}
	}
}

func TestCaptureKeepsAVLPackets(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "wiki", name+".hex"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	path := filepath.Join(t.TempDir(), "capture.hex")
	body := "# a session\n000f333536333037303432343431303133\n" + read("codec8-tcp1") + "\n" +
		read("codec12-getinfo") + "\n\n" + read("codec8e-tcp") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	packets, err := readCapture(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(packets) != 2 {
		t.Fatalf("kept %d packets, want 2", len(packets))
	}
}
