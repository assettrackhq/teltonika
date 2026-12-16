package teltonika

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestDecodeMessageWiki(t *testing.T) {
	cases := []struct {
		name      string
		codec     uint8
		typ       uint8
		timestamp uint32
		imei      string
		payload   string // exact, or a prefix when prefix is set
		prefix    bool
		size      int
	}{
		{name: "codec12-getinfo", codec: Codec12, typ: TypeCommand, payload: "getinfo"},
		{name: "codec12-getinfoResponse", codec: Codec12, typ: TypeResponse, payload: "INI:2019/7/22 7:22", prefix: true, size: 136},
		{name: "codec13-message", codec: Codec13, typ: TypeResponse, timestamp: 0x64e83281, payload: "hello lets test\r\n"},
		{name: "codec14-getver", codec: Codec14, typ: TypeCommand, imei: "352093081452251", payload: "getver"},
		{name: "codec14-getverResponse", codec: Codec14, typ: TypeResponse, imei: "352093081452251", payload: "Ver:03.18.14_04", prefix: true},
		{name: "codec15-message", codec: Codec15, typ: 0x0B, timestamp: 0x654b65a4, imei: "123456789123456", payload: "Hello!\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pkt := loadFrameHex(t, "wiki", tc.name)
			data, err := Data(pkt)
			if err != nil {
				t.Fatal(err)
			}
			var m Message
			if err := DecodeMessage(&m, data); err != nil {
				t.Fatal(err)
			}
			if m.Codec != tc.codec || m.Type != tc.typ || m.Timestamp != tc.timestamp {
				t.Fatalf("got codec %#x type %#x ts %#x", m.Codec, m.Type, m.Timestamp)
			}
			if tc.imei != "" {
				got, err := UnpackIMEI(m.IMEI)
				if err != nil || got != tc.imei {
					t.Fatalf("IMEI = %q, %v; want %q", got, err, tc.imei)
				}
			} else if m.IMEI != ([8]byte{}) {
				t.Fatalf("IMEI = %x, want zero", m.IMEI)
			}
			p := string(m.Payload)
			if tc.prefix && !strings.HasPrefix(p, tc.payload) || !tc.prefix && p != tc.payload {
				t.Fatalf("payload = %q, want %q", p, tc.payload)
			}
			if tc.size != 0 && len(m.Payload) != tc.size {
				t.Fatalf("payload is %d bytes, want %d", len(m.Payload), tc.size)
			}
			if got := AppendMessage(nil, &m); !bytes.Equal(got, pkt) {
				t.Fatalf("re-encoded\n%x\nwant\n%x", got, pkt)
			}
		})
	}
}

func TestDecodeMessageNACK(t *testing.T) {
	// The wiki's nACK example carries a wrong CRC, so the data field is cut out by hand.
	pkt := loadFrameHex(t, "wiki", "codec14-nack")
	var m Message
	if err := DecodeMessage(&m, pkt[8:len(pkt)-4]); err != nil {
		t.Fatal(err)
	}
	imei, err := UnpackIMEI(m.IMEI)
	if m.Type != TypeNACK || err != nil || imei != "352093081452468" || len(m.Payload) != 0 {
		t.Fatalf("got type %#x imei %q (%v) payload %q", m.Type, imei, err, m.Payload)
	}
}

func TestDecodeMessageTraccar(t *testing.T) {
	var n int
	for _, row := range loadFrameIndex(t, "traccar") {
		if row.transport != "tcp" || row.expect != "ok" || (row.codec != "0c" && row.codec != "0d") {
			continue
		}
		n++
		t.Run(row.name, func(t *testing.T) {
			data, err := Data(loadFrameHex(t, "traccar", row.name))
			if err != nil {
				t.Fatal(err)
			}
			var m Message
			if err := DecodeMessage(&m, data); err != nil {
				t.Fatal(err)
			}
			// Traccar sends Codec 13 with type 0x05 at line 90 and a photo chunk at 258.
			switch row.name {
			case "L0090":
				if m.Type != TypeCommand {
					t.Fatalf("type %#x, want 0x05", m.Type)
				}
			case "L0258":
				if m.Type != TypePhoto {
					t.Fatalf("type %#x, want 0x0D", m.Type)
				}
			}
		})
	}
	if n != 8 {
		t.Fatalf("ran %d Codec 12/13 vectors, want 8", n)
	}
}

func TestAppendMessageTraccarEncoder(t *testing.T) {
	want, _ := hex.DecodeString("00000000000000140c01050000000c7365746469676f7574203131010000bed5")
	got := AppendMessage(nil, &Message{Codec: Codec12, Type: TypeCommand, Payload: []byte("setdigout 11")})
	if !bytes.Equal(got, want) {
		t.Fatalf("got  %x\nwant %x", got, want)
	}
}

func TestDecodeMessageErrors(t *testing.T) {
	data, err := Data(loadFrameHex(t, "wiki", "codec13-message"))
	if err != nil {
		t.Fatal(err)
	}
	var m Message
	for i := range data {
		if err := DecodeMessage(&m, data[:i]); err == nil {
			t.Fatalf("prefix of %d bytes decoded", i)
		}
	}
	if err := DecodeMessage(&m, append(append([]byte{}, data...), 0)); !errors.Is(err, ErrLength) {
		t.Fatalf("trailing byte: %v, want ErrLength", err)
	}
	short := []byte{Codec13, 1, TypeResponse, 0, 0, 0, 3, 'a', 'b', 'c', 1}
	if err := DecodeMessage(&m, short); !errors.Is(err, ErrLength) {
		t.Fatalf("size 3 on Codec 13: %v, want ErrLength", err)
	}
	avl := []byte{Codec8, 1, 0, 0, 0, 0, 0, 0, 1}
	if err := DecodeMessage(&m, avl); !errors.Is(err, ErrCodec) {
		t.Fatalf("Codec 8: %v, want ErrCodec", err)
	}
	huge := []byte{Codec12, 1, TypeCommand, 0xFF, 0xFF, 0xFF, 0xFF, 1}
	if err := DecodeMessage(&m, huge); !errors.Is(err, ErrLength) {
		t.Fatalf("size 0xFFFFFFFF: %v, want ErrLength", err)
	}
}

func TestAppendMessagePanicsOnAVLCodec(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("no panic")
		}
	}()
	AppendMessage(nil, &Message{Codec: Codec8})
}

func TestIMEIBCD(t *testing.T) {
	b, err := PackIMEI("352093081452251")
	if err != nil || b != [8]byte{0x03, 0x52, 0x09, 0x30, 0x81, 0x45, 0x22, 0x51} {
		t.Fatalf("PackIMEI = %x, %v", b, err)
	}
	b, err = PackIMEI("0123456789123456")
	if err != nil || b != [8]byte{0x01, 0x23, 0x45, 0x67, 0x89, 0x12, 0x34, 0x56} {
		t.Fatalf("PackIMEI 16 digits = %x, %v", b, err)
	}
	for _, bad := range []string{"", "12a", "35209308145225a", "35209308145225"} {
		if _, err := PackIMEI(bad); !errors.Is(err, ErrIMEI) {
			t.Fatalf("PackIMEI(%q) = %v, want ErrIMEI", bad, err)
		}
	}
	if _, err := UnpackIMEI([8]byte{0x0A}); !errors.Is(err, ErrIMEI) {
		t.Fatalf("UnpackIMEI of a nibble over 9: %v, want ErrIMEI", err)
	}
	if s, _ := UnpackIMEI([8]byte{}); s != "0" {
		t.Fatalf("UnpackIMEI of zeros = %q, want \"0\"", s)
	}
}

func TestMessageAllocs(t *testing.T) {
	data, err := Data(loadFrameHex(t, "wiki", "codec15-message"))
	if err != nil {
		t.Fatal(err)
	}
	var m Message
	buf := make([]byte, 0, 256)
	if n := testing.AllocsPerRun(100, func() {
		_ = DecodeMessage(&m, data)
		buf = AppendMessage(buf[:0], &m)
	}); n != 0 {
		t.Fatalf("%v allocations per decode and encode", n)
	}
}
