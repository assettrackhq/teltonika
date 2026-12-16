package teltonika

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type avlVector struct {
	name      string
	transport string
	codec     string
	expect    string
}

func loadAVLIndex(t *testing.T, dir string) []avlVector {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", dir, "index.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []avlVector
	for _, line := range strings.Split(string(b), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 4 {
			t.Fatalf("bad index line: %q", line)
		}
		rows = append(rows, avlVector{name: f[0], transport: f[1], codec: f[2], expect: f[3]})
	}
	return rows
}

func loadAVLHex(t *testing.T, dir, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", dir, name+".hex"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func avlDataField(t *testing.T, transport string, b []byte) []byte {
	t.Helper()
	switch transport {
	case "tcp":
		if len(b) < 12 {
			t.Fatalf("tcp packet too short: %d", len(b))
		}
		return b[8 : len(b)-4]
	case "udp":
		if len(b) < 10 {
			t.Fatalf("udp packet too short: %d", len(b))
		}
		il := int(binary.BigEndian.Uint16(b[6:8]))
		if 8+il > len(b) {
			t.Fatalf("udp length %d exceeds packet %d", il, len(b))
		}
		return b[8+il:]
	}
	t.Fatalf("unknown transport %q", transport)
	return nil
}

func avlVectorData(t *testing.T, dir string, v avlVector) []byte {
	t.Helper()
	return avlDataField(t, v.transport, loadAVLHex(t, dir, v.name))
}

func avlCodecByte(codec string) uint8 {
	switch codec {
	case "08":
		return Codec8
	case "8e":
		return Codec8E
	case "10":
		return Codec16
	}
	return 0
}

func TestAVLVectors(t *testing.T) {
	dirs := []string{"wiki", "traccar"}
	for _, dir := range dirs {
		for _, v := range loadAVLIndex(t, dir) {
			if v.expect != "ok" || (v.codec != "08" && v.codec != "8e" && v.codec != "10") {
				continue
			}
			v := v
			t.Run(dir+"/"+v.name, func(t *testing.T) {
				data := avlVectorData(t, dir, v)
				var avl AVL
				if v.name == "L0219" || v.name == "L0223" {
					if err := (Decoder{}).Decode(&avl, data); err == nil {
						t.Fatal("Decode with Group16 off succeeded, want error")
					}
					if err := (Decoder{Group16: true}).Decode(&avl, data); err != nil {
						t.Fatalf("Decode with Group16 on: %v", err)
					}
				} else if err := (Decoder{}).Decode(&avl, data); err != nil {
					t.Fatalf("Decode: %v", err)
				}
				if avl.Codec != avlCodecByte(v.codec) {
					t.Fatalf("Codec = %#x, want %#x", avl.Codec, avlCodecByte(v.codec))
				}
				if len(avl.Records) == 0 {
					t.Fatal("no records decoded")
				}
			})
		}
	}
}

func decodeWikiAVL(t *testing.T, name string) AVL {
	t.Helper()
	raw := loadAVLHex(t, "wiki", name)
	var avl AVL
	if err := (Decoder{}).Decode(&avl, avlDataField(t, "tcp", raw)); err != nil {
		t.Fatalf("Decode %s: %v", name, err)
	}
	return avl
}

func TestAVLWikiFields(t *testing.T) {
	t.Run("codec8-tcp1", func(t *testing.T) {
		avl := decodeWikiAVL(t, "codec8-tcp1")
		if len(avl.Records) != 1 {
			t.Fatalf("records = %d, want 1", len(avl.Records))
		}
		r := avl.Records[0]
		if r.Timestamp != 1560161086000 || r.Priority != 1 || r.EventID != 1 {
			t.Fatalf("header = ts %d prio %d ev %d", r.Timestamp, r.Priority, r.EventID)
		}
		if r.GPS != (GPS{}) {
			t.Fatalf("GPS = %+v, want zero", r.GPS)
		}
		want := []IO{
			{ID: 21, Width: 1, Value: 3},
			{ID: 1, Width: 1, Value: 1},
			{ID: 66, Width: 2, Value: 0x5e0f},
			{ID: 241, Width: 4, Value: 0x601a},
			{ID: 78, Width: 8, Value: 0},
		}
		if !reflect.DeepEqual(r.IOs, want) {
			t.Fatalf("IOs = %+v, want %+v", r.IOs, want)
		}
	})

	t.Run("counts", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			want int
		}{
			{"codec8-tcp2", 1},
			{"codec8-tcp3", 2},
			{"codec8-udp", 1},
			{"codec8e-udp", 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var avl AVL
				raw := loadAVLHex(t, "wiki", tc.name)
				transport := "tcp"
				for _, v := range loadAVLIndex(t, "wiki") {
					if v.name == tc.name {
						transport = v.transport
					}
				}
				if err := (Decoder{}).Decode(&avl, avlDataField(t, transport, raw)); err != nil {
					t.Fatalf("Decode: %v", err)
				}
				if len(avl.Records) != tc.want {
					t.Fatalf("records = %d, want %d", len(avl.Records), tc.want)
				}
			})
		}
	})

	t.Run("codec8e-tcp", func(t *testing.T) {
		avl := decodeWikiAVL(t, "codec8e-tcp")
		if avl.Codec != Codec8E {
			t.Fatalf("Codec = %#x, want %#x", avl.Codec, Codec8E)
		}
		if len(avl.Records) != 1 {
			t.Fatalf("records = %d, want 1", len(avl.Records))
		}
		r := avl.Records[0]
		if r.EventID != 1 {
			t.Fatalf("EventID = %d, want 1", r.EventID)
		}
		want := []IO{
			{ID: 1, Width: 1, Value: 1},
			{ID: 17, Width: 2, Value: 0x1d},
			{ID: 16, Width: 4, Value: 0x015e2c88},
			{ID: 11, Width: 8, Value: 0x3544c87a},
			{ID: 14, Width: 8, Value: 0x1dd7e06a},
		}
		if !reflect.DeepEqual(r.IOs, want) {
			t.Fatalf("IOs = %+v, want %+v", r.IOs, want)
		}
		if len(r.NXs) != 0 {
			t.Fatalf("NXs = %+v, want empty", r.NXs)
		}
	})

	t.Run("codec16-tcp", func(t *testing.T) {
		avl := decodeWikiAVL(t, "codec16-tcp")
		if avl.Codec != Codec16 {
			t.Fatalf("Codec = %#x, want %#x", avl.Codec, Codec16)
		}
		if len(avl.Records) != 2 {
			t.Fatalf("records = %d, want 2", len(avl.Records))
		}
		r := avl.Records[0]
		if r.EventID != 11 || r.Generation != 5 {
			t.Fatalf("EventID = %d, Generation = %d, want 11, 5", r.EventID, r.Generation)
		}
		want := []IO{
			{ID: 1, Width: 1, Value: 0},
			{ID: 3, Width: 1, Value: 0},
			{ID: 11, Width: 2, Value: 0x27},
			{ID: 66, Width: 2, Value: 0x563a},
		}
		if !reflect.DeepEqual(r.IOs, want) {
			t.Fatalf("IOs = %+v, want %+v", r.IOs, want)
		}
	})

	t.Run("codec16-udpTruncated", func(t *testing.T) {
		for _, v := range loadAVLIndex(t, "wiki") {
			if v.name != "codec16-udpTruncated" {
				continue
			}
			data := avlVectorData(t, "wiki", v)
			var avl AVL
			if err := (Decoder{}).Decode(&avl, data); !errors.Is(err, ErrShort) {
				t.Fatalf("Decode error = %v, want ErrShort", err)
			}
			return
		}
		t.Fatal("codec16-udpTruncated not in wiki index")
	})
}

func TestAVLTraccarFields(t *testing.T) {
	load := func(t *testing.T, name string) AVL {
		t.Helper()
		b := loadAVLHex(t, "traccar", name)
		var avl AVL
		if err := (Decoder{}).Decode(&avl, avlDataField(t, "tcp", b)); err != nil {
			t.Fatalf("Decode %s: %v", name, err)
		}
		return avl
	}

	t.Run("L0209", func(t *testing.T) {
		avl := load(t, "L0209")
		r := &avl.Records[0]
		if r.Timestamp != 1796212570000 || r.GPS.Latitude != 216600599 || r.GPS.Longitude != 391108933 || r.GPS.Satellites != 3 || r.EventID != 240 {
			t.Fatalf("record = %+v", *r)
		}
		if v, n, ok := r.IO(69); v != 2 || n != 1 || !ok {
			t.Fatalf("IO(69) = (%d, %d, %v), want (2, 1, true)", v, n, ok)
		}
		if v, n, ok := r.IO(66); v != 0x3228 || n != 2 || !ok {
			t.Fatalf("IO(66) = (%#x, %d, %v), want (0x3228, 2, true)", v, n, ok)
		}
		// Traccar treats IO 69 = 2 as a no-fix marker; this package leaves IO 69
		// interpretation to the platform, so only the satellites and coordinates count.
		if !r.Valid() {
			t.Fatal("Valid() = false, want true")
		}
	})

	t.Run("L0213", func(t *testing.T) {
		avl := load(t, "L0213")
		r := &avl.Records[0]
		if v, n, ok := r.IO(10800); v != 0xFB5D || n != 2 || !ok {
			t.Fatalf("IO(10800) = (%#x, %d, %v), want (0xFB5D, 2, true)", v, n, ok)
		}
	})

	t.Run("L0230", func(t *testing.T) {
		avl := load(t, "L0230")
		r := &avl.Records[0]
		if v, n, ok := r.IO(800); v != 0x3249 || n != 4 || !ok {
			t.Fatalf("IO(800) = (%#x, %d, %v), want (0x3249, 4, true)", v, n, ok)
		}
	})
}

func TestRecordHelpers(t *testing.T) {
	r := Record{GPS: GPS{Latitude: 216600599, Longitude: 391108933, Satellites: 3}}
	lat, lon := r.Degrees()
	if math.Abs(lat-21.6600599) > 1e-9 || math.Abs(lon-39.1108933) > 1e-9 {
		t.Fatalf("Degrees() = (%v, %v), want (21.6600599, 39.1108933)", lat, lon)
	}
	if !r.Valid() {
		t.Fatal("Valid() = false with satellites and coordinates")
	}
	r.GPS.Satellites = 0
	if r.Valid() {
		t.Fatal("Valid() = true with zero satellites")
	}
	r.GPS.Satellites = 5
	r.GPS.Latitude = math.MaxInt32
	if r.Valid() {
		t.Fatal("Valid() = true with MaxInt32 latitude")
	}
	if _, _, ok := r.IO(42); ok {
		t.Fatal("IO(42) found on empty record")
	}
	if _, ok := r.NX(42); ok {
		t.Fatal("NX(42) found on empty record")
	}
	r.NXs = []NX{{ID: 7, Value: []byte{1, 2}}}
	if v, ok := r.NX(7); !ok || !reflect.DeepEqual(v, []byte{1, 2}) {
		t.Fatalf("NX(7) = (%v, %v)", v, ok)
	}
}

func TestAVLErrors(t *testing.T) {
	var base AVL
	if err := (Decoder{}).Decode(&base, func() []byte {
		var v avlVector
		for _, row := range loadAVLIndex(t, "wiki") {
			if row.name == "codec8-tcp3" {
				v = row
			}
		}
		if v.name == "" {
			t.Fatal("codec8-tcp3 not in wiki index")
		}
		return avlVectorData(t, "wiki", v)
	}()); err != nil {
		t.Fatalf("baseline Decode: %v", err)
	}

	data := func() []byte {
		var v avlVector
		for _, row := range loadAVLIndex(t, "wiki") {
			if row.name == "codec8-tcp3" {
				v = row
			}
		}
		return avlVectorData(t, "wiki", v)
	}()

	badCount := append([]byte(nil), data...)
	badCount[len(badCount)-1] ^= 1
	var avl AVL
	if err := (Decoder{}).Decode(&avl, badCount); !errors.Is(err, ErrCount) {
		t.Fatalf("count mismatch error = %v, want ErrCount", err)
	}

	trailing := append(append([]byte(nil), data...), 0)
	if err := (Decoder{}).Decode(&AVL{}, trailing); !errors.Is(err, ErrLength) {
		t.Fatalf("trailing byte error = %v, want ErrLength", err)
	}

	for k := 0; k < len(data)-1; k++ {
		if err := (Decoder{}).Decode(&AVL{}, data[:k]); err == nil {
			t.Fatalf("truncated to %d bytes: got nil error", k)
		}
	}

	for _, codec := range []byte{Codec7, Codec12} {
		bad := append([]byte(nil), data...)
		bad[0] = codec
		if err := (Decoder{}).Decode(&AVL{}, bad); !errors.Is(err, ErrCodec) {
			t.Fatalf("codec %#x error = %v, want ErrCodec", codec, err)
		}
	}
}

func TestAVLShortNXGroup(t *testing.T) {
	// Codec 8E, one record header, then an N1 group count of 0xFFFF with two bytes left.
	data := make([]byte, 34)
	data[0] = Codec8E
	data[1] = 1
	data[30] = 0xFF
	data[31] = 0xFF
	if err := (Decoder{}).Decode(&AVL{}, data); !errors.Is(err, ErrShort) {
		t.Fatalf("Decode error = %v, want ErrShort", err)
	}
}

func TestAVLDecodeReuseAllocs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		codec string
	}{
		{"codec8e-tcp", "8e"},
		{"codec16-tcp", "10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var v avlVector
			for _, row := range loadAVLIndex(t, "wiki") {
				if row.name == tc.name {
					v = row
				}
			}
			if v.name == "" {
				t.Fatalf("%s not in wiki index", tc.name)
			}
			data := avlVectorData(t, "wiki", v)
			var avl AVL
			if err := (Decoder{}).Decode(&avl, data); err != nil {
				t.Fatalf("first Decode: %v", err)
			}
			allocs := testing.AllocsPerRun(100, func() {
				if err := (Decoder{}).Decode(&avl, data); err != nil {
					t.Fatalf("Decode: %v", err)
				}
			})
			if allocs != 0 {
				t.Fatalf("allocs per decode = %v, want 0", allocs)
			}
		})
	}
}
