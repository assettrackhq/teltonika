// Package conformance decodes the shared vectors with this library and with
// alim-zanibekov/teltonika, an independent implementation, and compares the records.
package conformance

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ref "github.com/alim-zanibekov/teltonika"
	"github.com/assettrackhq/teltonika"
)

// element is one IO as both libraries can express it: the id and its big-endian bytes.
type element struct {
	ID    uint16
	Value string
}

type record struct {
	Timestamp  uint64
	Priority   uint8
	Lat, Lon   int32
	Altitude   int16
	Angle      uint16
	Speed      uint16
	Satellites uint8
	EventID    uint16
	Generation uint8
	Elements   []element
}

func ours(r *teltonika.Record) record {
	out := record{
		Timestamp: r.Timestamp, Priority: r.Priority,
		Lat: r.GPS.Latitude, Lon: r.GPS.Longitude, Altitude: r.GPS.Altitude,
		Angle: r.GPS.Angle, Speed: r.GPS.Speed, Satellites: r.GPS.Satellites,
		EventID: r.EventID, Generation: r.Generation,
	}
	for _, io := range r.IOs {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], io.Value)
		out.Elements = append(out.Elements, element{io.ID, hex.EncodeToString(b[8-int(io.Width):])})
	}
	for _, nx := range r.NXs {
		out.Elements = append(out.Elements, element{nx.ID, hex.EncodeToString(nx.Value)})
	}
	return out
}

func theirs(d *ref.Data, codec uint8) record {
	out := record{
		Timestamp: d.TimestampMs, Priority: d.Priority,
		Lat: int32(math.Round(d.Lat * 1e7)), Lon: int32(math.Round(d.Lng * 1e7)),
		Altitude: d.Altitude, Angle: d.Angle, Speed: d.Speed, Satellites: d.Satellites,
		EventID: d.EventID,
	}
	if codec == teltonika.Codec16 {
		out.Generation = uint8(d.GenerationType)
	}
	for _, e := range d.Elements {
		out.Elements = append(out.Elements, element{e.Id, hex.EncodeToString(e.Value)})
	}
	return out
}

type vector struct {
	name string
	pkt  []byte // whole TCP packet
	data []byte // its data field
}

// tcpVectors returns every vector that is a well-formed TCP data packet.
func tcpVectors(t *testing.T) []vector {
	t.Helper()
	files, err := filepath.Glob("../testdata/*/*.hex")
	if err != nil {
		t.Fatal(err)
	}
	var out []vector
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		pkt, err := hex.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil || len(pkt) < 12 || !bytes.Equal(pkt[:4], []byte{0, 0, 0, 0}) {
			continue
		}
		data, err := teltonika.Data(pkt)
		if err != nil {
			continue
		}
		name := filepath.Base(filepath.Dir(f)) + "/" + strings.TrimSuffix(filepath.Base(f), ".hex")
		out = append(out, vector{name, pkt, data})
	}
	return out
}

// TestAVL covers Codec 8, 8 Extended and 16: Codec 7 is left out because the
// reference does not read it.
func TestAVL(t *testing.T) {
	compared := 0
	for _, v := range tcpVectors(t) {
		var avl teltonika.AVL
		if v.data[0] == teltonika.Codec7 || (teltonika.Decoder{}).Decode(&avl, v.data) != nil {
			continue
		}
		compared++
		t.Run(v.name, func(t *testing.T) {
			_, dec, err := ref.DecodeTCPFromSlice(v.pkt)
			if err != nil {
				t.Fatalf("reference refuses a packet this library reads: %v", err)
			}
			if got := uint8(dec.Packet.CodecID); got != avl.Codec {
				t.Fatalf("codec: ours %#x, reference %#x", avl.Codec, got)
			}
			if len(dec.Packet.Data) != len(avl.Records) {
				t.Fatalf("records: ours %d, reference %d", len(avl.Records), len(dec.Packet.Data))
			}
			for i := range avl.Records {
				a, b := ours(&avl.Records[i]), theirs(&dec.Packet.Data[i], avl.Codec)
				if fmt.Sprint(a) != fmt.Sprint(b) {
					t.Errorf("record %d:\n ours      %+v\n reference %+v", i, a, b)
				}
			}
		})
	}
	if compared == 0 {
		t.Fatal("no vector compared")
	}
}

// TestMessages covers Codec 12, 13, 14 and 15: type, timestamp, IMEI and text.
func TestMessages(t *testing.T) {
	compared := 0
	for _, v := range tcpVectors(t) {
		var m teltonika.Message
		if teltonika.DecodeMessage(&m, v.data) != nil {
			continue
		}
		compared++
		t.Run(v.name, func(t *testing.T) {
			_, dec, err := ref.DecodeTCPFromSlice(v.pkt)
			if err != nil && (m.Type == teltonika.TypePhoto || m.Codec == teltonika.Codec13 && m.Type != teltonika.TypeResponse) {
				t.Skipf("the reference reads only type 0x05/0x06 on Codec 12 and 0x06 on Codec 13: %v", err)
			}
			if err != nil {
				t.Fatalf("reference refuses a packet this library reads: %v", err)
			}
			if len(dec.Packet.Messages) != 1 {
				t.Fatalf("reference messages = %d, want 1", len(dec.Packet.Messages))
			}
			r := dec.Packet.Messages[0]
			imei := ""
			if m.Codec == teltonika.Codec14 || m.Codec == teltonika.Codec15 {
				imei, err = teltonika.UnpackIMEI(m.IMEI)
				if err != nil {
					t.Fatal(err)
				}
			}
			a := fmt.Sprint(m.Type, m.Timestamp, imei, string(m.Payload))
			b := fmt.Sprint(uint8(r.Type), r.Timestamp, r.Imei, r.Text)
			if a != b {
				t.Errorf("\n ours      %q\n reference %q", a, b)
			}
		})
	}
	if compared == 0 {
		t.Fatal("no vector compared")
	}
}
