package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Rules: rules/platform/ffi.md — §§ 20, 53; rules/platform/abi.md — § 20.
func TestForeignBitfields(t *testing.T) {
	const prelude = `extern "C" type Flags struct { on: c::uint bit[1], mode: c::uint bit[3], _: c::uint bit[4], level: c::int bit[5], ok: c::bool bit[1], }
`
	invalid, access := diagnostics.InvalidForeignBitfield, diagnostics.ForeignBitfieldAccess
	for _, test := range []struct {
		name, source string
		code         string
		want         string
	}{
		{"construct and read", `fn Good() c::int { return Flags { on: 1, mode: 7, level: -16, ok: true }.level }`, "", ""},
		{"zero width", `extern "C" type Two struct { a: c::uint bit[3], _: c::uint bit[0], b: c::uint bit[3], }`, "", ""},
		{"constant width", `let Width: int := 3
extern "C" type Two struct { a: c::uint bit[Width], }`, "", ""},
		{"union member", `extern "C" type Word union { low: c::uint bit[5], all: c::uint, }`, "", ""},
		{"copy between equal fields", `fn Good(a: ref mut Flags, b: Flags) void { a.mode = b.mode }`, "", ""},
		{"copy to a wider field", `fn Good(a: ref mut Flags, b: Flags) void { a.mode = b.on }`, "", ""},
		{"proven range", `fn Good(a: ref mut Flags, v: c::uint) void { if v <= 7 { a.mode = v } }`, "", ""},
		{"low bits", `fn Good(a: ref mut Flags, v: c::uint) void { a.mode = c::uint(bit[3](v)) }`, "", ""},
		{"native struct", `type Bad struct { a: uint bit[3], }`, invalid, `Bad is not declared extern "C"`},
		{"too wide", `extern "C" type Bad struct { a: c::uint bit[33], }`, invalid, "is more than c::uint holds (32)"},
		{"wide bool", `extern "C" type Bad struct { a: c::bool bit[2], }`, invalid, "is more than c::bool holds (1)"},
		{"named zero width", `extern "C" type Bad struct { a: c::uint bit[0], }`, invalid, "only an unnamed bitfield can"},
		{"negative width", `extern "C" type Bad struct { a: c::uint bit[-1], }`, invalid, "is negative"},
		{"no width", `extern "C" type Bad struct { a: c::uint bit[], }`, invalid, "has no width"},
		{"runtime width", `extern "C" type Bad struct { a: c::uint bit[1.5], }`, invalid, "must be a compile-time integer"},
		{"floating base", `extern "C" type Bad struct { a: c::float bit[3], }`, invalid, "cannot carry a C bitfield"},
		{"layout modifier", `extern "C" type Bad struct { a: c::uint bit[3] minAlign(4), }`, invalid, "cannot have the layout modifier minAlign"},
		{"only unnamed", `extern "C" type Bad struct { _: c::uint bit[3], }`, diagnostics.IllegalForeignType, "has only unnamed bitfields"},
		{"constant above", `fn Bad(a: ref mut Flags) void { a.mode = 8 }`, access, "value 8 does not fit C bitfield mode"},
		{"constant below", `fn Bad(a: ref mut Flags) void { a.level = -17 }`, access, "value -17 does not fit C bitfield level"},
		{"literal field", `fn Bad() Flags { return Flags { on: 2, mode: 0, level: 0, ok: false } }`, access, "value 2 does not fit C bitfield on"},
		{"unproven", `fn Bad(a: ref mut Flags, v: c::uint) void { a.mode = v }`, access, "the value is not proven to fit 0..7"},
		{"copy to a narrower field", `fn Bad(a: ref mut Flags, b: Flags) void { a.on = b.mode }`, access, "the value is not proven to fit 0..1"},
		{"compound", `fn Bad(a: ref mut Flags) void { a.mode += 1 }`, access, "compound assignment +="},
		{"reference", `fn Bad(a: ref Flags) void { let r := ref a.mode
discard r }`, access, "C bitfield mode is not independently addressable"},
		{"pointer", `fn Bad(a: ref mut Flags) void { unsafe { let p := a.mode.Ptr
discard p } }`, access, "C bitfield mode is not independently addressable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, errors := analyzeForeignStructs(t, prelude+test.source)
			found := false
			for _, err := range errors {
				if strings.Contains(err.Message, "is never used") {
					continue
				}
				if test.want == "" {
					t.Errorf("unexpected error: %s", err.Message)
				}
				found = found || err.ID == test.code && strings.Contains(err.Message, test.want)
			}
			if test.want != "" && !found {
				t.Errorf("errors = %v, want %s %q", errors, test.code, test.want)
			}
		})
	}
}
