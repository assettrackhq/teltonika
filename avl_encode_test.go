package teltonika

import (
	"bytes"
	"testing"
)

// Every AVL vector that decodes re-encodes to its own bytes, so the encoder and the
// decoder read the layout the same way.
func TestAppendAVLRoundTrip(t *testing.T) {
	var n int
	for _, dir := range []string{"wiki", "traccar"} {
		for _, row := range loadFrameIndex(t, dir) {
			if row.transport != "tcp" || row.expect != "ok" {
				continue
			}
			if row.codec != "08" && row.codec != "8e" && row.codec != "10" {
				continue
			}
			// L0219 and L0223 carry Codec 8's 16-byte group, which the encoder does not write.
			if row.name == "L0219" || row.name == "L0223" {
				continue
			}
			n++
			t.Run(dir+"/"+row.name, func(t *testing.T) {
				pkt := loadFrameHex(t, dir, row.name)
				data, err := Data(pkt)
				if err != nil {
					t.Fatal(err)
				}
				var p AVL
				if err := (Decoder{}).Decode(&p, data); err != nil {
					t.Fatal(err)
				}
				if got := AppendAVL(nil, &p); !bytes.Equal(got, pkt) {
					t.Fatalf("re-encoded\n%x\nwant\n%x", got, pkt)
				}
			})
		}
	}
	if n != 38 {
		t.Fatalf("ran %d AVL vectors, want 38", n)
	}
}

func TestAppendAVLPanics(t *testing.T) {
	cases := map[string]AVL{
		"codec":   {Codec: Codec12},
		"width":   {Codec: Codec8E, Records: []Record{{IOs: []IO{{ID: 1, Width: 3}}}}},
		"nx in 8": {Codec: Codec8, Records: []Record{{NXs: []NX{{ID: 1}}}}},
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("no panic")
				}
			}()
			AppendAVL(nil, &p)
		})
	}
}

func TestAppendAVLAllocs(t *testing.T) {
	data, err := Data(loadFrameHex(t, "wiki", "codec8e-tcp"))
	if err != nil {
		t.Fatal(err)
	}
	var p AVL
	if err := (Decoder{}).Decode(&p, data); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 0, 512)
	if n := testing.AllocsPerRun(100, func() { buf = AppendAVL(buf[:0], &p) }); n != 0 {
		t.Fatalf("%v allocations per encode", n)
	}
}
