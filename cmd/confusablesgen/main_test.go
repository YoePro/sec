package main

import (
	"bytes"
	"go/format"
	"os"
	"strings"
	"testing"
)

// Each checked-in table must be exactly what the generator produces from the
// pinned Unicode data, so the confusable data cannot drift independently.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 2.2–2.3
func TestGeneratedConfusableTablesAreCurrent(t *testing.T) {
	for pinned, constraint := range map[string]string{"15.0.0": "!go1.27", "17.0.0": "go1.27"} {
		data, err := os.ReadFile("../../third_party/unicode/" + pinned + "/confusables.txt")
		if err != nil {
			t.Fatal(err)
		}
		version, mappings, err := parseConfusables(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if version != pinned || len(mappings) < 6000 {
			t.Fatalf("version %q with %d mappings", version, len(mappings))
		}
		want, err := format.Source(renderTable(version, constraint, mappings))
		if err != nil {
			t.Fatal(err)
		}
		name := "internal/lexer/confusables_table" + pinned + ".go"
		got, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("%s is stale; run go generate ./internal/lexer", name)
		}
	}
	if _, _, err := parseConfusables(strings.NewReader("0041 ; 0061 ; MA\n")); err == nil {
		t.Fatal("data without a version header was accepted")
	}
}
