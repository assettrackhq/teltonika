//go:generate go run ./gen -in gen/avl-ids.json -out table_gen.go -conflicts gen/conflicts.tsv

// Package ids provides Teltonika AVL ID metadata per device model.
package ids

import (
	"regexp"
	"sort"
	"strings"
)

// Type is how Teltonika says to read an ID's raw value.
type Type uint8

const (
	Unsigned Type = iota + 1
	Signed
	HEX
	ASCII
)

// Row is one AVL ID as Teltonika publishes it for a model.
type Row struct {
	ID         uint16
	Name       string
	Bytes      int // fixed width in bytes, 0 when the source gives a range or "Variable"
	Type       Type
	Min, Max   string  // as published, "" when absent
	Multiplier float64 // 0 when the source gives none (or 0): Scale then uses 1
	Unit       string
	Group      string
	Values     map[string]string // enum labels keyed by the decimal value, nil when none
	HexLE      bool              // the value is little-endian and shown as 16 hex digits (ID 78 iButton)
}

// Lookup returns the row for id as model reports it. An empty or unknown model uses the
// common table: ids every model that lists them agrees on.
func Lookup(model string, id uint16) (Row, bool) {
	model = strings.TrimSpace(model)
	table := common
	if model != "" {
		if entries, ok := byModel[model]; ok {
			table = entries
		}
	}
	i := sort.Search(len(table), func(i int) bool { return table[i].id >= id })
	if i < len(table) && table[i].id == id {
		return rows[table[i].row], true
	}
	return Row{}, false
}

// Scale reads raw as r says, sign-extending a Signed value from length bytes, and applies
// the multiplier.
func Scale(r Row, raw uint64, length int) float64 {
	var v float64
	if r.Type == Signed {
		if length >= 1 && length <= 7 {
			shift := uint(64 - length*8)
			v = float64(int64(raw<<shift) >> shift)
		} else {
			v = float64(int64(raw))
		}
	} else {
		v = float64(raw)
	}
	m := r.Multiplier
	if m == 0 {
		m = 1
	}
	if length == 1 && r.ID >= 701 && r.ID <= 704 && strings.HasPrefix(r.Name, "BLE Temperature") {
		// The FMC650 page: a one-byte BLE sensor's temperature is in tenths, a two-byte one's in hundredths.
		m = 0.1
	}
	return v * m
}

var (
	fm6Re = regexp.MustCompile(`^FM.6..$`)
	fmbRe = regexp.MustCompile(`^(FM[B-Z]...|MTB100|MSP500)$`)
	tatRe = regexp.MustCompile(`^T.T...$`)
	ftRe  = regexp.MustCompile(`^(FT[A-Z]|AT[CM])\d{3}$`)
)

// Family names the firmware family a model belongs to, or "" when the model is not known.
func Family(model string) string {
	model = strings.TrimSpace(model)
	switch {
	case fm6Re.MatchString(model):
		return "FM6"
	case fmbRe.MatchString(model):
		return "FMB"
	case tatRe.MatchString(model):
		return "TAT"
	case ftRe.MatchString(model):
		return "FT"
	}
	return ""
}
