package teltonika

import (
	"math"
	"reflect"
	"testing"
)

func loadCodec7(t *testing.T, name string) []byte {
	t.Helper()
	b := loadAVLHex(t, "traccar", name)
	return b[8 : len(b)-4]
}

func TestAVLCodec7L0155(t *testing.T) {
	data := loadCodec7(t, "L0155")
	var avl AVL
	if err := (Decoder{}).Decode(&avl, data); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if avl.Codec != Codec7 {
		t.Fatalf("Codec = %#x, want Codec7", avl.Codec)
	}
	if len(avl.Records) != 4 {
		t.Fatalf("records = %d, want 4", len(avl.Records))
	}
	r0 := avl.Records[0]
	if r0.Priority != 1 || r0.Timestamp != 1447191346000 {
		t.Fatalf("r0 header = prio %d ts %d", r0.Priority, r0.Timestamp)
	}
	if r0.Valid() || r0.GPS.Latitude != math.MaxInt32 {
		t.Fatalf("r0 GPS = %+v, want invalid with Latitude MaxInt32", r0.GPS)
	}
	if want := []IO{{240, 1, 1}}; !reflect.DeepEqual(r0.IOs, want) {
		t.Fatalf("r0 IOs = %+v, want %+v", r0.IOs, want)
	}

	r1 := avl.Records[1]
	if r1.Timestamp != 1447192307000 {
		t.Fatalf("r1 Timestamp = %d", r1.Timestamp)
	}
	want1 := GPS{Latitude: 447913055, Longitude: 184797592, Altitude: 141, Angle: 0, Speed: 2, Satellites: 9}
	if r1.GPS != want1 || !r1.Valid() {
		t.Fatalf("r1 GPS = %+v, want %+v", r1.GPS, want1)
	}
	if want := []IO{{240, 1, 1}}; !reflect.DeepEqual(r1.IOs, want) {
		t.Fatalf("r1 IOs = %+v, want %+v", r1.IOs, want)
	}

	r3 := avl.Records[3]
	if r3.Timestamp != 1447193379000 {
		t.Fatalf("r3 Timestamp = %d", r3.Timestamp)
	}
	if r3.Cell.Signal != 26 || r3.Cell.Operator != 21803 {
		t.Fatalf("r3 Cell = %+v", r3.Cell)
	}
	if r3.Valid() {
		t.Fatalf("r3 GPS = %+v, want invalid", r3.GPS)
	}
	want3 := []IO{{1, 1, 100}, {244, 1, 0}, {221, 1, 0}, {240, 1, 1}, {67, 2, 4108}, {5, 4, 5}}
	if !reflect.DeepEqual(r3.IOs, want3) {
		t.Fatalf("r3 IOs = %+v, want %+v", r3.IOs, want3)
	}
}

func TestAVLCodec7L0179(t *testing.T) {
	data := loadCodec7(t, "L0179")
	var avl AVL
	if err := (Decoder{}).Decode(&avl, data); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(avl.Records) != 2 {
		t.Fatalf("records = %d, want 2", len(avl.Records))
	}
	r0 := avl.Records[0]
	if r0.Timestamp != 1375309835000 {
		t.Fatalf("r0 Timestamp = %d", r0.Timestamp)
	}
	want := GPS{Latitude: 444401894, Longitude: 260931263, Altitude: 61, Satellites: 5}
	if r0.GPS != want {
		t.Fatalf("r0 GPS = %+v, want %+v", r0.GPS, want)
	}
	if wantCell := (Cell{LAC: 100, ID: 33791}); r0.Cell != wantCell {
		t.Fatalf("r0 Cell = %+v, want %+v", r0.Cell, wantCell)
	}
	if len(r0.IOs) != 0 {
		t.Fatalf("r0 IOs = %+v, want none", r0.IOs)
	}
}

func TestAVLCodec7L0175(t *testing.T) {
	data := loadCodec7(t, "L0175")
	var avl AVL
	if err := (Decoder{}).Decode(&avl, data); err == nil {
		t.Fatal("Decode: got nil error")
	}
}

func TestAVLCodec7Truncated(t *testing.T) {
	data := loadCodec7(t, "L0155")
	for k := 0; k < len(data); k++ {
		if err := (Decoder{}).Decode(&AVL{}, data[:k]); err == nil {
			t.Fatalf("truncated to %d bytes: got nil error", k)
		}
	}
}

func TestAVLCodec7ReuseAllocs(t *testing.T) {
	data := loadCodec7(t, "L0155")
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
}
