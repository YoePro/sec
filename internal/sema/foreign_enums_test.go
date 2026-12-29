package sema

import (
	"strings"
	"testing"
)

// Rules: rules/platform/ffi.md — §§ 16, 19; rules/declarations/enums.md — §§ 12, 19.
func TestForeignEnums(t *testing.T) {
	const prelude = `extern "C" type Color enum { Red = 1, Green = 2, }
extern "C" type Level enum { Low = -5, High = 7, }
extern "C" fn Next(c: Color, l: ref mut Level) Color
`
	for _, test := range []struct{ name, source, want string }{
		{"in a C struct", `extern "C" type Pen struct { c: Color, all: Level[2], }`, ""},
		{"counted from zero", `extern "C" type Day enum { Mon, Tue, Wed, }`, ""},
		{"counted with iota", `extern "C" type Day enum { Mon = iota + 1, Tue, Wed, }`, ""},
		{"value in range", `fn Good(v: uint32) Color { return Color(v) }`, ""},
		{"value needs a test", `fn Bad(v: int32) Color { return Color(v) }`, "Result[Color, EnumValueError]"},
		{"unnamed constant", `fn Good() Color { return Color(99) }`, ""},
		{"negative constant", `fn Bad() Color { return Color(-1) }`, "value -1 overflows Color"},
		{"to its integer", `fn Good(c: Color) uint32 { return uint32(c) }`, ""},
		{"to a smaller integer", `fn Bad(c: Color) int32 { return int32(c) }`, "Result[int32, ConversionError]"},
		{"match with fallback", `fn Good(c: Color) int { match c { Color.Red => { return 1 }
_ => { return 2 } } }`, ""},
		{"match without fallback", `fn Bad(c: Color) int { match c { Color.Red => { return 1 }
Color.Green => { return 2 } } }`, "non-exhaustive match for C enum Color"},
		{"no default", `fn Bad() void { let mut c: Color }`, "because the type has no default value"},
		{"chosen default", `extern "C" type Mode enum { Off = 0, On default = 1, }
fn Good() Mode { let mut m: Mode
return m }`, ""},
		{"omission after a number", `extern "C" type Day enum { Mon = 1, Tue, Wed, }`, "Day.Tue needs its value written out: C gives it 2"},
		{"omission counts on", `extern "C" type Day enum { Mon = 1, Tue, Wed, }`, "Day.Wed needs its value written out: C gives it 3"},
		{"too wide", `extern "C" type Big enum { Low = -1, High = 9223372036854775808, }`, "no C enum of the selected target holds every value of Big"},
		{"ordinary enum in a C function", `enum Plain { A, }
extern "C" fn Bad(p: Plain) void`, "a closed Sec enum is not a C enum"},
		{"other enum", `fn Bad(c: Color, l: Level) bool { return c == l }`, "cannot compare Color and Level"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, errors := analyzeForeignStructs(t, prelude+test.source)
			var text strings.Builder
			for _, err := range errors {
				if !strings.Contains(err.Message, "is never used") {
					text.WriteString(err.Message + "\n")
				}
			}
			if test.want == "" && text.Len() != 0 || !strings.Contains(text.String(), test.want) {
				t.Errorf("errors = %q, want %q", text.String(), test.want)
			}
		})
	}
}
