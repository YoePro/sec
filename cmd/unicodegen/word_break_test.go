package main

import (
	"strings"
	"testing"
)

func TestWordBreakRanges(t *testing.T) {
	header := "# WordBreakProperty-" + unicodeVersion + ".txt\n"
	var db ucdDatabase
	// Inputs are grouped by property, not ordered by code point.
	src := header + "05D0; Hebrew_Letter\n0042; ALetter\n0041; ALetter\n"
	if err := db.parseWordBreak(strings.NewReader(src), unicodeVersion); err != nil {
		t.Fatal(err)
	}
	if len(db.wordBreak) != 2 || db.wordBreak[0] != (wordRange{codePointRange{'A', 'B'}, "ALetter"}) ||
		db.wordBreak[1] != (wordRange{codePointRange{0x05D0, 0x05D0}, "HebrewLetter"}) {
		t.Fatalf("unexpected ranges: %v", db.wordBreak)
	}
	for _, bad := range []string{
		"", header, "# WordBreakProperty-17.0.0.txt\n0041; ALetter\n",
		header + "0041; Unrecognized\n", header + "0041\n",
		header + "0042..0041; ALetter\n", header + "D7FF..E000; Extend\n",
		header + "0041..005A; ALetter\n005A; Numeric\n",
	} {
		if err := db.parseWordBreak(strings.NewReader(bad), unicodeVersion); err == nil {
			t.Errorf("accepted invalid Word_Break data %q", bad)
		}
	}
}

func TestWordBreakRepositoryOutput(t *testing.T) {
	db, err := loadUCD(repositoryUCD, unicodeVersion)
	if err != nil {
		t.Fatal(err)
	}
	output := string(renderWordBreak(db))
	for _, span := range db.wordBreak {
		if !strings.Contains(output, "\n    "+span.class+"\n") {
			t.Fatalf("missing enum member %q", span.class)
		}
	}
	if !strings.Contains(output, "return _WB.Other") {
		t.Fatal("missing default Word_Break value")
	}
}
