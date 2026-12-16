package teltonika

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"
)

func TestUDPVectors(t *testing.T) {
	cases := []struct {
		dir, name   string
		packetID    uint16
		avlPacketID uint8
		imei        string
		codec       uint8
		records     int
	}{
		{"wiki", "codec8-udp", 0xCAFE, 0x05, "352093086403655", Codec8, 1},
		{"wiki", "codec8e-udp", 0xCAFE, 0x07, "352093086403655", Codec8E, 0},
		{"traccar", "L0276", 0xCAFE, 0x22, "357454072713975", Codec8, 0},
	}
	for _, tc := range cases {
		t.Run(tc.dir+"/"+tc.name, func(t *testing.T) {
			dgram := loadAVLHex(t, tc.dir, tc.name)
			var h UDPHeader
			data, err := SplitUDP(&h, dgram)
			if err != nil {
				t.Fatalf("SplitUDP: %v", err)
			}
			if h.PacketID != tc.packetID {
				t.Fatalf("PacketID = %#x, want %#x", h.PacketID, tc.packetID)
			}
			if h.AVLPacketID != tc.avlPacketID {
				t.Fatalf("AVLPacketID = %#x, want %#x", h.AVLPacketID, tc.avlPacketID)
			}
			if string(h.IMEI) != tc.imei {
				t.Fatalf("IMEI = %q, want %q", h.IMEI, tc.imei)
			}
			var avl AVL
			if err := (Decoder{}).Decode(&avl, data); err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if avl.Codec != tc.codec {
				t.Fatalf("Codec = %#x, want %#x", avl.Codec, tc.codec)
			}
			if tc.records > 0 && len(avl.Records) != tc.records {
				t.Fatalf("got %d records, want %d", len(avl.Records), tc.records)
			}
		})
	}
}

func TestUDPTruncatedLength(t *testing.T) {
	dgram := loadAVLHex(t, "wiki", "codec16-udpTruncated")
	var h UDPHeader
	if _, err := SplitUDP(&h, dgram); !errors.Is(err, ErrLength) {
		t.Fatalf("SplitUDP err = %v, want ErrLength", err)
	}
}

func TestUDPAppendAck(t *testing.T) {
	want, _ := hex.DecodeString("0005cafe010501")
	if got := AppendUDPAck(nil, 0xCAFE, 0x05, 1); !bytes.Equal(got, want) {
		t.Fatalf("AppendUDPAck = %x, want %x", got, want)
	}
	prefix := []byte{0xAA, 0xBB}
	got := AppendUDPAck(append([]byte(nil), prefix...), 0xCAFE, 0x05, 1)
	if !bytes.Equal(got[:len(prefix)], prefix) {
		t.Fatalf("prefix changed: got %x", got[:len(prefix)])
	}
	if !bytes.Equal(got[len(prefix):], want) {
		t.Fatalf("ack = %x, want %x", got[len(prefix):], want)
	}
}

func TestUDPTruncations(t *testing.T) {
	dgram := loadAVLHex(t, "wiki", "codec8-udp")
	for k := 0; k < len(dgram); k++ {
		var h UDPHeader
		if _, err := SplitUDP(&h, dgram[:k]); err == nil {
			t.Fatalf("SplitUDP(dgram[:%d]) succeeded, want error", k)
		}
	}
}

func TestUDPBadIMEI(t *testing.T) {
	dgram := append([]byte(nil), loadAVLHex(t, "wiki", "codec8-udp")...)
	dgram[8] = 'x'
	var h UDPHeader
	if _, err := SplitUDP(&h, dgram); !errors.Is(err, ErrIMEI) {
		t.Fatalf("SplitUDP err = %v, want ErrIMEI", err)
	}
}

func TestUDPAllocs(t *testing.T) {
	dgram := loadAVLHex(t, "wiki", "codec8-udp")
	allocs := testing.AllocsPerRun(100, func() {
		var h UDPHeader
		if _, err := SplitUDP(&h, dgram); err != nil {
			panic(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("SplitUDP allocated %v times, want 0", allocs)
	}
}

func FuzzSplitUDP(f *testing.F) {
	addSeeds(f, false)
	f.Fuzz(func(t *testing.T, dgram []byte) {
		var h UDPHeader
		data, err := SplitUDP(&h, dgram)
		if err != nil {
			return
		}
		if 8+len(h.IMEI)+len(data) != len(dgram) {
			t.Fatalf("header %d + IMEI %d + data %d != datagram %d", 8, len(h.IMEI), len(data), len(dgram))
		}
	})
}
