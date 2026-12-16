package teltonika

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type frameRow struct {
	name      string
	transport string
	codec     string
	expect    string
}

func loadFrameIndex(t *testing.T, dir string) []frameRow {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", dir, "index.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []frameRow
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 4 {
			t.Fatalf("%s: malformed index line %q", dir, line)
		}
		rows = append(rows, frameRow{name: f[0], transport: f[1], codec: f[2], expect: f[3]})
	}
	return rows
}

func loadFrameHex(t *testing.T, dir, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", dir, name+".hex"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("%s/%s: %v", dir, name, err)
	}
	return raw
}

func TestCRC16Known(t *testing.T) {
	if got := CRC16([]byte("123456789")); got != 0xBB3D {
		t.Fatalf("CRC16(123456789) = %04x, want bb3d", got)
	}
	cases := []struct {
		name string
		want uint16
	}{
		{"codec8-tcp1", 0xC7CF},
		{"codec8e-tcp", 0x2994},
		{"codec16-tcp", 0x5FB3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pkt := loadFrameHex(t, "wiki", tc.name)
			data := pkt[8 : len(pkt)-4]
			if got := binary.BigEndian.Uint16(pkt[len(pkt)-2:]); got != tc.want {
				t.Fatalf("carried CRC = %04x, want %04x", got, tc.want)
			}
			if got := CRC16(data); got != tc.want {
				t.Fatalf("CRC16(data) = %04x, want %04x", got, tc.want)
			}
		})
	}
	t.Run("codec14-nack", func(t *testing.T) {
		pkt := loadFrameHex(t, "wiki", "codec14-nack")
		data := pkt[8 : len(pkt)-4]
		if got := binary.BigEndian.Uint16(pkt[len(pkt)-2:]); got != 0x32AC {
			t.Fatalf("carried CRC = %04x, want 32ac", got)
		}
		if got := CRC16(data); got != 0x635E {
			t.Fatalf("CRC16(data) = %04x, want 635e", got)
		}
		if _, err := Data(pkt); !errors.Is(err, ErrCRC) {
			t.Fatalf("Data err = %v, want ErrCRC", err)
		}
	})
}

func TestFrameIndex(t *testing.T) {
	for _, dir := range []string{"traccar", "wiki"} {
		for _, row := range loadFrameIndex(t, dir) {
			if row.transport == "udp" {
				continue
			}
			t.Run(dir+"/"+row.name, func(t *testing.T) {
				pkt := loadFrameHex(t, dir, row.name)
				kind, got, rest, err := Split(pkt, 0)
				switch row.transport {
				case "imei":
					if err != nil || kind != KindIMEI || len(rest) != 0 {
						t.Fatalf("Split = (%v, %d bytes, rest %d, %v), want IMEI", kind, len(got), len(rest), err)
					}
					if _, err := IMEI(got); err != nil {
						t.Fatalf("IMEI: %v", err)
					}
				case "keepalive":
					if err != nil || kind != KindKeepAlive || !bytes.Equal(got, []byte{0xFF}) || len(rest) != 0 {
						t.Fatalf("Split = (%v, %x, rest %d, %v), want keep-alive", kind, got, len(rest), err)
					}
				case "tcp":
					switch row.expect {
					case "ok":
						if err != nil || kind != KindData || len(rest) != 0 {
							t.Fatalf("Split = (%v, %d bytes, rest %d, %v), want data", kind, len(got), len(rest), err)
						}
						data, err := Data(got)
						if err != nil {
							t.Fatalf("Data: %v", err)
						}
						if again := AppendData(nil, data); !bytes.Equal(again, pkt) {
							t.Fatalf("AppendData = %x, want %x", again, pkt)
						}
					case "crc":
						if err != nil || kind != KindData || len(rest) != 0 {
							t.Fatalf("Split = (%v, %d bytes, rest %d, %v), want data", kind, len(got), len(rest), err)
						}
						if _, err := Data(got); !errors.Is(err, ErrCRC) {
							t.Fatalf("Data err = %v, want ErrCRC", err)
						}
					case "length":
						rejected := len(rest) > 0
						if kind == KindNone && err == nil {
							rejected = true
						}
						if kind == KindData {
							if _, err := Data(got); err != nil {
								rejected = true
							}
						}
						if !rejected {
							t.Fatalf("Split = (%v, %d bytes, rest %d, %v) and Data accepted it", kind, len(got), len(rest), err)
						}
					default:
						t.Fatalf("unknown expect %q", row.expect)
					}
				default:
					t.Fatalf("unknown transport %q", row.transport)
				}
			})
		}
	}
}

func TestFrameVectors(t *testing.T) {
	t.Run("L0015", func(t *testing.T) {
		pkt := loadFrameHex(t, "traccar", "L0015")
		kind, got, rest, err := Split(pkt, 0)
		if err != nil || kind != KindIMEI || len(rest) != 0 {
			t.Fatalf("Split = (%v, %d bytes, rest %d, %v), want IMEI", kind, len(got), len(rest), err)
		}
		imei, err := IMEI(got)
		if err != nil || imei != "123456789012345" {
			t.Fatalf("IMEI = %q, %v", imei, err)
		}
	})
	t.Run("L0204", func(t *testing.T) {
		pkt := loadFrameHex(t, "traccar", "L0204")
		kind, got, rest, err := Split(pkt, 0)
		if err != nil || kind != KindKeepAlive || !bytes.Equal(got, []byte{0xFF}) || len(rest) != 0 {
			t.Fatalf("Split = (%v, %x, rest %d, %v), want keep-alive", kind, got, len(rest), err)
		}
	})
}

func TestFrameStream(t *testing.T) {
	first := loadFrameHex(t, "wiki", "codec8-tcp1")
	second := loadFrameHex(t, "wiki", "codec8-tcp2")
	stream := append(append(append([]byte{}, first...), 0xFF), second...)

	kind, pkt, rest, err := Split(stream, 0)
	if err != nil || kind != KindData || !bytes.Equal(pkt, first) {
		t.Fatalf("first Split = (%v, %d bytes, %v)", kind, len(pkt), err)
	}
	if _, err := Data(pkt); err != nil {
		t.Fatalf("first Data: %v", err)
	}
	if len(rest) == 0 || rest[0] != 0xFF {
		t.Fatalf("rest starts with %x, want ff", rest[:min(len(rest), 1)])
	}

	kind, pkt, rest, err = Split(rest, 0)
	if err != nil || kind != KindKeepAlive || !bytes.Equal(pkt, []byte{0xFF}) {
		t.Fatalf("keep-alive Split = (%v, %x, %v)", kind, pkt, err)
	}

	kind, pkt, rest, err = Split(rest, 0)
	if err != nil || kind != KindData || !bytes.Equal(pkt, second) || len(rest) != 0 {
		t.Fatalf("second Split = (%v, %d bytes, rest %d, %v)", kind, len(pkt), len(rest), err)
	}
	if _, err := Data(pkt); err != nil {
		t.Fatalf("second Data: %v", err)
	}
}

func TestFramePrefixes(t *testing.T) {
	pkt := loadFrameHex(t, "wiki", "codec8-tcp1")
	for i := 0; i < len(pkt); i++ {
		kind, got, rest, err := Split(pkt[:i], 0)
		if kind != KindNone || got != nil || err != nil || !bytes.Equal(rest, pkt[:i]) {
			t.Fatalf("prefix %d: Split = (%v, %v, rest %d, %v), want KindNone with buf", i, kind, got, len(rest), err)
		}
	}
}

func TestFrameLimits(t *testing.T) {
	var huge [12]byte
	binary.BigEndian.PutUint32(huge[4:8], 0xFFFFFFF0)
	kind, _, _, err := Split(huge[:], 0)
	if !errors.Is(err, ErrTooBig) || kind != KindNone {
		t.Fatalf("Split huge = (%v, %v), want ErrTooBig", kind, err)
	}

	data := make([]byte, 101-12)
	pkt := AppendData(nil, data)
	if len(pkt) != 101 {
		t.Fatalf("packet is %d bytes, want 101", len(pkt))
	}
	kind, _, rest, err := Split(pkt, 100)
	if !errors.Is(err, ErrTooBig) || kind != KindNone {
		t.Fatalf("Split max=100 = (%v, rest %d, %v), want ErrTooBig", kind, len(rest), err)
	}
	kind, got, rest, err := Split(pkt, 101)
	if err != nil || kind != KindData || len(got) != 101 || len(rest) != 0 {
		t.Fatalf("Split max=101 = (%v, %d bytes, rest %d, %v), want data", kind, len(got), len(rest), err)
	}
}

func TestFrameAppendAck(t *testing.T) {
	if got := AppendAck(nil, 2); !bytes.Equal(got, []byte{0, 0, 0, 2}) {
		t.Fatalf("AppendAck(nil, 2) = %x, want 00000002", got)
	}
}

func TestFrameAllocs(t *testing.T) {
	pkt := loadFrameHex(t, "wiki", "codec8-tcp1")
	allocs := testing.AllocsPerRun(100, func() {
		kind, got, rest, err := Split(pkt, 0)
		if kind != KindData || len(rest) != 0 || err != nil {
			panic("Split failed")
		}
		if _, err := Data(got); err != nil {
			panic(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("Split+Data allocated %v times, want 0", allocs)
	}
}

func TestFrameIMEIWidth(t *testing.T) {
	packet := func(digits string) []byte {
		return append(binary.BigEndian.AppendUint16(nil, uint16(len(digits))), digits...)
	}
	short := packet("12345")
	kind, got, rest, err := Split(short, 0)
	if err != nil || kind != KindIMEI || len(got) != len(short) || len(rest) != 0 {
		t.Fatalf("Split short IMEI = (%v, %d bytes, rest %d, %v), want the whole IMEI packet", kind, len(got), len(rest), err)
	}
	for digits, ok := range map[string]bool{
		"12345":             false,
		"35209308145225":    false,
		"352093081452251":   true,
		"3520930814522510":  true,
		"35209308145225101": false,
	} {
		_, err := IMEI(packet(digits))
		if (err == nil) != ok {
			t.Errorf("IMEI(%q) err = %v, want ok=%v", digits, err, ok)
		}
	}
}
