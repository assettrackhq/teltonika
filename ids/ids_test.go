package ids

import (
	"math"
	"testing"
)

func TestLookup(t *testing.T) {
	r, ok := Lookup("FMB920", 66)
	if !ok {
		t.Fatal("FMB920 66 not found")
	}
	if r.Name != "External Voltage" || r.Bytes != 2 || r.Type != Unsigned || r.Multiplier != 0.001 || r.Unit != "V" {
		t.Fatalf("unexpected row: %+v", r)
	}

	c1, ok := Lookup("", 66)
	if !ok {
		t.Fatal("common 66 not found")
	}
	c2, ok := Lookup("NOPE", 66)
	if !ok {
		t.Fatal("unknown model 66 not found")
	}
	if c1.Name != r.Name || c2.Name != r.Name || c1.Multiplier != r.Multiplier || c2.Multiplier != r.Multiplier {
		t.Fatalf("common mismatch: %+v %+v", c1, c2)
	}

	ign, ok := Lookup("", 239)
	if !ok || ign.Name != "Ignition" || ign.Bytes != 1 {
		t.Fatalf("unexpected ignition: %+v ok=%v", ign, ok)
	}

	for _, tc := range []struct {
		model string
		id    uint16
	}{
		{"", 22},
		{"", 16},
		{"FMB110", 6},
		{"FMB640", 141},
		{"TFT100", 815},
		{"FMB920", 177},
		{"", 13392},
	} {
		if row, ok := Lookup(tc.model, tc.id); ok {
			t.Errorf("Lookup(%q, %d) = %+v, want not found", tc.model, tc.id, row)
		}
	}

	ib, ok := Lookup("FMB640", 78)
	if !ok || ib.Name != "iButton" || !ib.HexLE {
		t.Fatalf("unexpected iButton: %+v ok=%v", ib, ok)
	}

	ferry, ok := Lookup("FMC650", 10456)
	if !ok || ferry.Name != "FerryTrainStatus" {
		t.Fatalf("unexpected FMC650 10456: %+v ok=%v", ferry, ok)
	}
}

func TestScale(t *testing.T) {
	cases := []struct {
		row  Row
		raw  uint64
		len  int
		want float64
	}{
		{Row{Type: Signed, Multiplier: 0.01}, 0xFB5D, 2, -11.87},
		{Row{Type: Signed, Multiplier: 0.01}, 0xFB5D, 8, 643.49},
		{Row{Type: Unsigned, Multiplier: 0.001}, 12873, 4, 12.873},
		{Row{Type: Unsigned}, 12873, 4, 12873},
	}
	for _, tc := range cases {
		got := Scale(tc.row, tc.raw, tc.len)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("Scale(%+v, %#x, %d) = %v, want %v", tc.row, tc.raw, tc.len, got, tc.want)
		}
	}
}

func TestFamily(t *testing.T) {
	cases := map[string]string{
		"FMB920": "FMB",
		"FMB640": "FM6",
		"FMC650": "FM6",
		"MTB100": "FMB",
		"MSP500": "FMB",
		"TAT100": "TAT",
		"FTC880": "FT",
		"GH5200": "",
	}
	for model, want := range cases {
		if got := Family(model); got != want {
			t.Errorf("Family(%q) = %q, want %q", model, got, want)
		}
	}
}

func TestOutOfRangeIDLeftOut(t *testing.T) {
	if _, ok := Lookup("FMB641", 58915); ok {
		t.Fatal("124451 from the wiki must not wrap into id 58915")
	}
}

func TestScaleBLETemperatureWidth(t *testing.T) {
	for _, id := range []uint16{701, 704} {
		row, ok := Lookup("FMC650", id)
		if !ok {
			t.Fatalf("FMC650 %d not found", id)
		}
		if got := Scale(row, 0x0960, 2); math.Abs(got-24.0) > 1e-9 {
			t.Errorf("Scale(%d, 2 bytes) = %v, want 24", id, got)
		}
		if got := Scale(row, 0xF6, 1); math.Abs(got-(-1.0)) > 1e-9 {
			t.Errorf("Scale(%d, 1 byte) = %v, want -1", id, got)
		}
		if got := Scale(row, 0xFF9C, 2); math.Abs(got-(-1.0)) > 1e-9 {
			t.Errorf("Scale(%d, 0xFF9C, 2) = %v, want -1", id, got)
		}
	}

	row, ok := Lookup("FMB920", 66)
	if !ok {
		t.Fatal("FMB920 66 not found")
	}
	m := row.Multiplier
	if m == 0 {
		m = 1
	}
	if got := Scale(row, 5, 1); math.Abs(got-5*m) > 1e-9 {
		t.Errorf("Scale(FMB920 66, 5, 1) = %v, want %v", got, 5*m)
	}
}
