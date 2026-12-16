package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

type rawRow struct {
	ID         int               `json:"id"`
	Name       string            `json:"name"`
	Bytes      string            `json:"bytes"`
	Type       string            `json:"type"`
	Models     []string          `json:"models"`
	Min        any               `json:"min"`
	Max        any               `json:"max"`
	Multiplier any               `json:"multiplier"`
	Units      any               `json:"units"`
	Values     map[string]string `json:"values"`
	Group      string            `json:"group"`
}

type Row struct {
	ID         uint16
	Name       string
	Bytes      int
	Type       uint8
	Min, Max   string
	Multiplier float64
	Unit       string
	Group      string
	Values     map[string]string
	HexLE      bool
}

type conflict struct {
	model  string
	id     int
	reason string
}

type occurrence struct {
	row    Row
	rowIdx int
	models []string
}

func text(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	default:
		return fmt.Sprint(t)
	}
}

func parseType(s string) (uint8, bool) {
	switch s {
	case "Unsigned":
		return 1, true
	case "Signed":
		return 2, true
	case "HEX":
		return 3, true
	case "ASCII":
		return 4, true
	}
	return 0, false
}

func typeName(t uint8) string {
	switch t {
	case 1:
		return "Unsigned"
	case 2:
		return "Signed"
	case 3:
		return "HEX"
	case 4:
		return "ASCII"
	}
	return ""
}

func parseBytes(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func parseMultiplier(v any) (float64, error) {
	if v == nil {
		return 0, nil
	}
	s := text(v)
	if s == "" {
		return 0, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("multiplier %q: %w", s, err)
	}
	return f, nil
}

func normalizeModels(in []string) []string {
	out := make([]string, 0, len(in))
	for _, raw := range in {
		m := strings.TrimSpace(raw)
		m = strings.TrimRight(m, ", ")
		if m == "" || m == "[Expand]" {
			continue
		}
		out = append(out, m)
	}
	return out
}

func rowKey(r Row) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d\x00%q\x00%d\x00%d\x00%q\x00%q\x00%x\x00%q\x00%q\x00%t",
		r.ID, r.Name, r.Bytes, r.Type, r.Min, r.Max, math.Float64bits(r.Multiplier), r.Unit, r.Group, r.HexLE)
	if len(r.Values) > 0 {
		keys := make([]string, 0, len(r.Values))
		for k := range r.Values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "\x00%q=%q", k, r.Values[k])
		}
	}
	return b.String()
}

func generate(in io.Reader) (table, conflicts []byte, err error) {
	dec := json.NewDecoder(in)
	dec.UseNumber()
	var raw []rawRow
	if err := dec.Decode(&raw); err != nil {
		return nil, nil, err
	}

	var conflictsList []conflict
	var occs []occurrence
	var rows []Row
	rowIndex := make(map[string]int)

	for _, rr := range raw {
		// The wiki has ids past the u16 a record carries (124451 is 12451 with a stray
		// digit); the generator leaves them out rather than guess which id was meant.
		if rr.ID < 0 || rr.ID > math.MaxUint16 {
			conflictsList = append(conflictsList, conflict{model: "-", id: rr.ID, reason: "id"})
			continue
		}
		id := uint16(rr.ID)
		typ, ok := parseType(rr.Type)
		if !ok {
			conflictsList = append(conflictsList, conflict{model: "-", id: rr.ID, reason: "type"})
			continue
		}
		mult, err := parseMultiplier(rr.Multiplier)
		if err != nil {
			return nil, nil, err
		}
		r := Row{
			ID:         id,
			Name:       rr.Name,
			Bytes:      parseBytes(rr.Bytes),
			Type:       typ,
			Min:        text(rr.Min),
			Max:        text(rr.Max),
			Multiplier: mult,
			Unit:       text(rr.Units),
			Group:      rr.Group,
			Values:     rr.Values,
			HexLE:      rr.ID == 78 && rr.Name == "iButton",
		}
		if len(r.Values) == 0 {
			r.Values = nil
		}
		key := rowKey(r)
		idx, exists := rowIndex[key]
		if !exists {
			idx = len(rows)
			rows = append(rows, r)
			rowIndex[key] = idx
		}
		occs = append(occs, occurrence{row: r, rowIdx: idx, models: normalizeModels(rr.Models)})
	}

	byModelSets := make(map[string]map[uint16]map[int]struct{})
	for _, o := range occs {
		for _, m := range o.models {
			ids := byModelSets[m]
			if ids == nil {
				ids = make(map[uint16]map[int]struct{})
				byModelSets[m] = ids
			}
			set := ids[o.row.ID]
			if set == nil {
				set = make(map[int]struct{})
				ids[o.row.ID] = set
			}
			set[o.rowIdx] = struct{}{}
		}
	}

	modelNames := make([]string, 0, len(byModelSets))
	for m := range byModelSets {
		modelNames = append(modelNames, m)
	}
	sort.Strings(modelNames)

	type entry struct {
		id, row uint16
	}
	byModel := make(map[string][]entry, len(modelNames))
	for _, m := range modelNames {
		var entries []entry
		for id, set := range byModelSets[m] {
			if len(set) > 1 {
				conflictsList = append(conflictsList, conflict{model: m, id: int(id), reason: "rows"})
				continue
			}
			for idx := range set {
				entries = append(entries, entry{id: id, row: uint16(idx)})
			}
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].id < entries[j].id })
		byModel[m] = entries
	}

	type commonState struct {
		rowIdx   int
		name     string
		bytes    int
		typ      uint8
		mult     float64
		disagree bool
	}
	commonStates := make(map[uint16]*commonState)
	for _, o := range occs {
		st := commonStates[o.row.ID]
		if st == nil {
			commonStates[o.row.ID] = &commonState{
				rowIdx: o.rowIdx,
				name:   o.row.Name,
				bytes:  o.row.Bytes,
				typ:    o.row.Type,
				mult:   o.row.Multiplier,
			}
			continue
		}
		if st.name != o.row.Name || st.bytes != o.row.Bytes || st.typ != o.row.Type || st.mult != o.row.Multiplier {
			st.disagree = true
		}
	}
	var common []entry
	for id, st := range commonStates {
		if !st.disagree {
			common = append(common, entry{id: id, row: uint16(st.rowIdx)})
		}
	}
	sort.Slice(common, func(i, j int) bool { return common[i].id < common[j].id })

	sort.SliceStable(conflictsList, func(i, j int) bool {
		if conflictsList[i].model != conflictsList[j].model {
			return conflictsList[i].model < conflictsList[j].model
		}
		return conflictsList[i].id < conflictsList[j].id
	})
	var cb strings.Builder
	cb.WriteString("# model\tid\treason\n")
	for _, c := range conflictsList {
		fmt.Fprintf(&cb, "%s\t%d\t%s\n", c.model, c.id, c.reason)
	}

	var b strings.Builder
	b.WriteString("// Code generated by ids/gen; DO NOT EDIT.\n\n")
	b.WriteString("package ids\n\n")
	b.WriteString("type entry struct{ id, row uint16 }\n\n")
	b.WriteString("var rows = []Row{\n")
	for _, r := range rows {
		b.WriteString("\t")
		b.WriteString(rowLiteral(r))
		b.WriteString(",\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("var byModel = map[string][]entry{\n")
	for _, m := range modelNames {
		fmt.Fprintf(&b, "\t%q: {\n", m)
		for _, e := range byModel[m] {
			fmt.Fprintf(&b, "\t\t{%d, %d},\n", e.id, e.row)
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("var common = []entry{\n")
	for _, e := range common {
		fmt.Fprintf(&b, "\t{%d, %d},\n", e.id, e.row)
	}
	b.WriteString("}\n")

	formatted, err := format.Source([]byte(b.String()))
	if err != nil {
		return nil, nil, err
	}
	return formatted, []byte(cb.String()), nil
}

func rowLiteral(r Row) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("ID: %d", r.ID))
	parts = append(parts, fmt.Sprintf("Name: %q", r.Name))
	if r.Bytes != 0 {
		parts = append(parts, fmt.Sprintf("Bytes: %d", r.Bytes))
	}
	parts = append(parts, fmt.Sprintf("Type: %s", typeName(r.Type)))
	if r.Min != "" {
		parts = append(parts, fmt.Sprintf("Min: %q", r.Min))
	}
	if r.Max != "" {
		parts = append(parts, fmt.Sprintf("Max: %q", r.Max))
	}
	if r.Multiplier != 0 {
		parts = append(parts, fmt.Sprintf("Multiplier: %s", strconv.FormatFloat(r.Multiplier, 'g', -1, 64)))
	}
	if r.Unit != "" {
		parts = append(parts, fmt.Sprintf("Unit: %q", r.Unit))
	}
	if r.Group != "" {
		parts = append(parts, fmt.Sprintf("Group: %q", r.Group))
	}
	if len(r.Values) > 0 {
		keys := make([]string, 0, len(r.Values))
		for k := range r.Values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var vb []string
		for _, k := range keys {
			vb = append(vb, fmt.Sprintf("%q: %q", k, r.Values[k]))
		}
		parts = append(parts, fmt.Sprintf("Values: map[string]string{%s}", strings.Join(vb, ", ")))
	}
	if r.HexLE {
		parts = append(parts, "HexLE: true")
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func main() {
	inPath := flag.String("in", "gen/avl-ids.json", "input JSON")
	outPath := flag.String("out", "table_gen.go", "output Go file")
	conflictPath := flag.String("conflicts", "gen/conflicts.tsv", "output conflicts TSV")
	flag.Parse()

	f, err := os.Open(*inPath)
	if err != nil {
		panic(err)
	}
	defer f.Close()

	table, conflicts, err := generate(f)
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(*outPath, table, 0o644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(*conflictPath, conflicts, 0o644); err != nil {
		panic(err)
	}
}
