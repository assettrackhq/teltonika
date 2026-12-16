package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestGeneratedFilesCurrent(t *testing.T) {
	f, err := os.Open("avl-ids.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	table, conflicts, err := generate(f)
	if err != nil {
		t.Fatal(err)
	}

	wantTable, err := os.ReadFile("../table_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(table, wantTable) {
		t.Fatal("table_gen.go is out of date; run go generate ./ids")
	}

	wantConflicts, err := os.ReadFile("conflicts.tsv")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(conflicts, wantConflicts) {
		t.Fatal("conflicts.tsv is out of date; run go generate ./ids")
	}

	var rows, types, ids int
	for _, line := range strings.Split(strings.TrimRight(string(wantConflicts), "\n"), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 3 {
			t.Fatalf("malformed conflict line %q", line)
		}
		switch parts[2] {
		case "rows":
			rows++
		case "type":
			types++
		case "id":
			ids++
		}
	}
	if rows != 145 || types != 3 || ids != 1 {
		t.Fatalf("conflict counts: rows=%d type=%d id=%d, want 145, 3 and 1", rows, types, ids)
	}
}
