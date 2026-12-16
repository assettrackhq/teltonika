package teltonika

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDecodePhotoHeader(t *testing.T) {
	var c PhotoChunk
	m := Message{Codec: Codec12, Type: TypePhoto, Payload: mustHex(t, "01598493ed00001000")}
	sub, err := DecodePhoto(&c, &m)
	if err != nil {
		t.Fatal(err)
	}
	if sub != PhotoHeader || c.ID != 0x598493ed || c.Size != 4096 || c.Data != nil {
		t.Fatalf("got subtype %d chunk %+v", sub, c)
	}
}

func TestDecodePhotoChunk(t *testing.T) {
	var c PhotoChunk
	m := Message{Codec: Codec12, Type: TypePhoto, Payload: mustHex(t, "0200000007000008000003aabbcc")}
	sub, err := DecodePhoto(&c, &m)
	if err != nil {
		t.Fatal(err)
	}
	if sub != PhotoData || c.ID != 7 || c.Size != 0 || c.Offset != 2048 || !bytes.Equal(c.Data, []byte{0xaa, 0xbb, 0xcc}) {
		t.Fatalf("got subtype %d chunk %+v", sub, c)
	}
}

func TestAppendPhotoRequest(t *testing.T) {
	pkt := AppendPhotoRequest(nil, 1, 0, 2048)
	data, err := Data(pkt)
	if err != nil {
		t.Fatal(err)
	}
	var m Message
	if err := DecodeMessage(&m, data); err != nil {
		t.Fatal(err)
	}
	if m.Codec != Codec12 || m.Type != TypePhoto {
		t.Fatalf("got codec %#x type %#x", m.Codec, m.Type)
	}
	if got, want := hex.EncodeToString(m.Payload), "0200000001000000000800"; got != want {
		t.Fatalf("payload = %s, want %s", got, want)
	}
	if got, want := hex.EncodeToString(pkt[:20]), "00000000000000130c010d0000000b0200000001"; got != want {
		t.Fatalf("packet prefix = %s, want %s", got, want)
	}
}

func TestDecodePhotoErrors(t *testing.T) {
	cases := []struct {
		name string
		m    Message
		want error
	}{
		{
			name: "subtype0",
			m:    Message{Codec: Codec12, Type: TypePhoto, Payload: mustHex(t, "00")},
			want: ErrCodec,
		},
		{
			name: "shortHeader",
			m:    Message{Codec: Codec12, Type: TypePhoto, Payload: mustHex(t, "01598493ed")},
			want: ErrLength,
		},
		{
			name: "chunkLengthMismatch",
			m:    Message{Codec: Codec12, Type: TypePhoto, Payload: mustHex(t, "0200000007000008000004aabbcc")},
			want: ErrLength,
		},
		{
			name: "codec13",
			m:    Message{Codec: Codec13, Type: TypePhoto, Payload: mustHex(t, "01598493ed00001000")},
			want: ErrCodec,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c PhotoChunk
			if _, err := DecodePhoto(&c, &tc.m); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestDecodePhotoNoAlloc(t *testing.T) {
	payload := mustHex(t, "0200000007000008000003aabbcc")
	m := Message{Codec: Codec12, Type: TypePhoto, Payload: payload}
	var c PhotoChunk
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := DecodePhoto(&c, &m); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("DecodePhoto allocates %v times per run", allocs)
	}
}
