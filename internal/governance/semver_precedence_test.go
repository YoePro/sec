package governance

import (
	"strings"
	"testing"
)

func TestSemVerPrecedenceReleaseAndPrereleaseOrdering(t *testing.T) {
	ordered := []string{"0.9.9", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1", "1.1.0", "2.0.0"}
	for i, a := range ordered {
		for j, b := range ordered {
			order, err := CompareVersionPrecedence(*targetVersion(t, a), *targetVersion(t, b))
			expected := 0
			if i < j {
				expected = -1
			}
			if i > j {
				expected = 1
			}
			if err != nil || order != expected {
				t.Fatalf("%s vs %s: %d %v, want %d", a, b, order, err, expected)
			}
		}
	}
}

func TestSemVerPrecedenceBuildAsciiAndWideNumbers(t *testing.T) {
	for _, tc := range []struct {
		a, b  string
		order int
	}{
		{"1.0.0+first", "1.0.0+second", 0},
		{"1.0.0-rc.1+one", "1.0.0-rc.1+two", 0},
		{"1.0.0-0", "1.0.0-a", -1},
		{"1.0.0-1", "1.0.0--", -1},
		{"1.0.0-A", "1.0.0-a", -1},
		{"1.0.0-alpha", "1.0.0-alpha.0", -1},
		{"1.0.0-rc.9", "1.0.0-rc.10", -1},
		{"99999999999999999999.0.0", "100000000000000000000.0.0", -1},
		{"1.99999999999999999999.0", "1.100000000000000000000.0", -1},
		{"1.0.99999999999999999999", "1.0.100000000000000000000", -1},
		{"1.0.0-" + strings.Repeat("9", 400), "1.0.0-1" + strings.Repeat("0", 400), -1},
	} {
		a, b := *targetVersion(t, tc.a), *targetVersion(t, tc.b)
		order, err := CompareVersionPrecedence(a, b)
		reverse, reverseErr := CompareVersionPrecedence(b, a)
		if err != nil || reverseErr != nil || order != tc.order || reverse != -tc.order {
			t.Fatal(tc, order, reverse, err, reverseErr)
		}
		if a.String() != tc.a || b.String() != tc.b {
			t.Fatal("comparison rewrote version spelling")
		}
	}
	for _, pair := range [][2]Version{{{}, *targetVersion(t, "1.0.0")}, {*targetVersion(t, "1.0.0"), {}}, {Version{text: "1.0.0-01"}, *targetVersion(t, "1.0.0")}} {
		if _, err := CompareVersionPrecedence(pair[0], pair[1]); err == nil {
			t.Fatal("invalid version compared successfully")
		}
	}
}

func TestVersionFilterExactAndCumulativeBoundaries(t *testing.T) {
	for _, tc := range []struct {
		mode             VersionFilterMode
		boundary, target string
		matches          bool
	}{
		{ExactVersion, "1.0.0", "1.0.0", true},
		{ExactVersion, "1.0.0", "1.0.0+build", false},
		{ExactVersion, "1.0.0+one", "1.0.0+two", false},
		{ExactVersion, "1.0.0-rc.1", "1.0.0", false},
		{CumulativeVersions, "1.0.0+one", "1.0.0+two", true},
		{CumulativeVersions, "1.0.0", "1.0.0-rc.1", true},
		{CumulativeVersions, "1.0.0-rc.1", "1.0.0", false},
		{CumulativeVersions, "1.0.0-rc.1+one", "1.0.0-rc.1+two", true},
		{CumulativeVersions, "1.0.0-rc.1", "1.0.0-rc.2", false},
		{CumulativeVersions, "1.0.0", "0.9.9", true},
	} {
		filter := VersionFilter{Mode: tc.mode, Version: targetVersion(t, tc.boundary)}
		matches, err := filter.Matches(*targetVersion(t, tc.target))
		if err != nil || matches != tc.matches {
			t.Fatal(tc, matches, err)
		}
	}
	if matches, err := (VersionFilter{}).Matches(*targetVersion(t, "999.0.0-alpha")); err != nil || !matches {
		t.Fatal(matches, err)
	}
	for _, filter := range []VersionFilter{{Mode: "unknown"}, {Mode: ExactVersion}, {Mode: CumulativeVersions, Version: &Version{}}, {Mode: AllVersions, Version: targetVersion(t, "1.0.0")}} {
		if _, err := filter.Matches(*targetVersion(t, "1.0.0")); err == nil {
			t.Fatal("invalid filter accepted", filter)
		}
	}
	if _, err := (VersionFilter{}).Matches(Version{}); err == nil {
		t.Fatal("all-versions hid invalid target")
	}
}
