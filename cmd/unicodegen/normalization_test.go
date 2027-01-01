package main

import (
	"slices"
	"strings"
	"testing"
)

// TestNormalizationData checks derived normalization facts of the pinned UCD.
// Rules: sec/stdlib/str/stdlib_str.md — § 6.12 normalize.sec.
func TestNormalizationData(t *testing.T) {
	db, err := loadUCD("../../third_party/unicode/18.0.0/ucd", "18.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		value  rune
		compat bool
		want   []rune
	}{
		{0x1E69, false, []rune{0x73, 0x323, 0x307}}, // recursive
		{0xFB01, false, []rune{0xFB01}},
		{0xFB01, true, []rune{'f', 'i'}},
		{0x212B, false, []rune{'A', 0x30A}}, // singleton
	} {
		got, err := db.fullDecomposition(test.value, test.compat, 0)
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("U+%04X compat=%t: %X, %v; want %X", test.value, test.compat, got, err, test.want)
		}
	}
	composed := map[rune]bool{}
	for _, entry := range db.canonicalCompositions() {
		composed[entry[2]] = true
	}
	// A singleton, a script exclusion and a non-starter are never composed.
	for value, want := range map[rune]bool{0xC5: true, 0x212B: false, 0x958: false, 0x344: false} {
		if composed[value] != want {
			t.Errorf("U+%04X composed = %t, want %t", value, composed[value], want)
		}
	}
	if db.combiningClass[0x301] != 230 || db.combiningClass['a'] != 0 {
		t.Error("unexpected combining classes")
	}
}

// TestNormalizationInputValidation rejects malformed normalization fields.
func TestNormalizationInputValidation(t *testing.T) {
	db := &ucdDatabase{combiningClass: map[rune]uint8{}, decomposition: map[rune]decompositionMapping{}}
	for _, fields := range [][2]string{{"256", ""}, {"x", ""}, {"0", "<compat"}, {"0", "0041 0042 0043"}, {"0", "XYZ"}} {
		if db.parseNormalizationFields('a', fields[0], fields[1]) == nil {
			t.Errorf("accepted %q", fields)
		}
	}
	if db.parseCompositionExclusions(strings.NewReader("# CompositionExclusions-1.0.0.txt\n0958\n"), "18.0.0") == nil {
		t.Error("accepted another version")
	}
	db.decomposition['a'] = decompositionMapping{runes: []rune{'b', 'a'}}
	if _, err := db.fullDecomposition('a', false, 0); err == nil {
		t.Error("accepted a cyclic decomposition")
	}
}
