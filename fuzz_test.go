package teltonika

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func addSeeds(f *testing.F, dataFields bool) {
	f.Helper()
	files, err := filepath.Glob("testdata/*/*.hex")
	if err != nil {
		f.Fatal(err)
	}
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		raw, err := hex.DecodeString(strings.TrimSpace(string(b)))
		if err != nil {
			f.Fatal(err)
		}
		if dataFields {
			raw, err = Data(raw)
			if err != nil {
				continue
			}
		}
		f.Add(raw)
	}
}

func FuzzSplit(f *testing.F) {
	addSeeds(f, false)
	f.Fuzz(func(t *testing.T, buf []byte) {
		for len(buf) > 0 {
			kind, pkt, rest, err := Split(buf, 0)
			if err != nil || kind == KindNone {
				return
			}
			if len(pkt)+len(rest) != len(buf) {
				t.Fatalf("pkt %d + rest %d != buf %d", len(pkt), len(rest), len(buf))
			}
			if len(rest) >= len(buf) {
				t.Fatalf("rest %d did not shrink buf %d", len(rest), len(buf))
			}
			buf = rest
		}
	})
}

func FuzzData(f *testing.F) {
	addSeeds(f, false)
	f.Fuzz(func(t *testing.T, b []byte) {
		data, err := Data(b)
		if err != nil {
			return
		}
		if !bytes.Equal(data, b[8:len(b)-4]) {
			t.Fatalf("data = %x, want %x", data, b[8:len(b)-4])
		}
	})
}

func FuzzDecode(f *testing.F) {
	addSeeds(f, true)
	var d Decoder
	var avl AVL
	f.Fuzz(func(t *testing.T, data []byte) {
		if err := d.Decode(&avl, data); err != nil {
			return
		}
		if avl.Codec == Codec7 {
			return
		}
		e1 := AppendAVL(nil, &avl)
		field, err := Data(e1)
		if err != nil {
			t.Fatalf("Data(AppendAVL): %v", err)
		}
		var fresh AVL
		if err := d.Decode(&fresh, field); err != nil {
			t.Fatalf("re-decode: %v", err)
		}
		if e2 := AppendAVL(nil, &fresh); !bytes.Equal(e2, e1) {
			t.Fatalf("round trip mismatch:\n got %x\nwant %x", e2, e1)
		}
	})
}

func FuzzDecodeMessage(f *testing.F) {
	addSeeds(f, true)
	f.Fuzz(func(t *testing.T, data []byte) {
		var m Message
		if err := DecodeMessage(&m, data); err != nil {
			return
		}
		pkt := AppendMessage(nil, &m)
		field, err := Data(pkt)
		if err != nil {
			t.Fatalf("Data(AppendMessage): %v", err)
		}
		var got Message
		if err := DecodeMessage(&got, field); err != nil {
			t.Fatalf("re-decode: %v", err)
		}
		if got.Codec != m.Codec || got.Type != m.Type || got.Timestamp != m.Timestamp || got.IMEI != m.IMEI || !bytes.Equal(got.Payload, m.Payload) {
			t.Fatalf("round trip mismatch: got %+v, want %+v", got, m)
		}
	})
}
