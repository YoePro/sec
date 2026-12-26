package sema

import (
	"strings"
	"testing"
)

// TestRemainderIntervalProvesConversions: a remainder is smaller than its
// divisor, never larger than its dividend, and has the dividend's sign.
//
// Rules: rules/foundations/operators.md — § 23(5);
// rules/types/types.md — "Exact integer conversion proof".
func TestRemainderIntervalProvesConversions(t *testing.T) {
	for _, tc := range []struct {
		name, parameters, value string
		valid                   bool
	}{
		{"unsigned", "v: uint64", "uint8(v % 256)", true},
		{"unsigned too large", "v: uint64", "uint8(v % 257)", false},
		{"clock second", "v: uint64", "int8((v % 60000000000) / 1000000000)", true},
		{"signed", "v: int64", "int8(v % 128)", true},
		{"signed negative divisor", "v: int64", "int8(v % -128)", true},
		{"signed too large", "v: int64", "int8(v % 129)", false},
		{"signed to unsigned", "v: int64", "uint8(v % 100)", false},
		{"small dividend", "v: uint8", "int16(uint16(v) % 60000)", true},
		{"unknown divisor", "v: uint64, d: uint64", "uint8(v % d)", false},
		{"bounded divisor", "v: uint64, d: uint8", "uint8(v % (uint64(d) + 1))", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errors := analyzeSource(t, "module main\nfn Use("+tc.parameters+") void {\n    discard "+tc.value+"\n}\n")
			if tc.valid && len(errors) != 0 || !tc.valid && (len(errors) != 1 || !strings.Contains(errors[0].Message, "requires try")) {
				t.Fatalf("valid=%v: %+v", tc.valid, errors)
			}
		})
	}
}
