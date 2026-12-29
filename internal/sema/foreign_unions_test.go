package sema

import (
	"strings"
	"testing"
)

// Rules: rules/platform/ffi.md — § 18; rules/memory/borrowing.md — § 7.
func TestForeignUnions(t *testing.T) {
	const prelude = `extern "C" type Value union { whole: c::int, real: c::double, }
extern "C" fn Take(value: Value, target: ref mut Value) Value
`
	for _, test := range []struct{ name, source, want string }{
		{"in a C struct", `extern "C" type Tagged struct { kind: c::int, value: Value, all: Value[2], }`, ""},
		{"one member", `fn Good() Value { return Value { real: 1.5 } }`, ""},
		{"no member", `fn Bad() Value { return Value {} }`, "C union Value must be given one member"},
		{"two members", `fn Bad() Value { return Value { whole: 1, real: 1.5 } }`, "C union Value is given more than one member"},
		{"spread", `fn Bad(value: Value) Value { return Value { value... } }`, "a C union cannot be built with a spread"},
		{"unknown member", `fn Bad() Value { return Value { other: 1 } }`, "unknown field"},
		{"no default", `fn Bad() void { let mut value: Value }`, "because the type has no default value"},
		{"not comparable", `fn Bad(a: Value, b: Value) bool { return a == b }`, "cannot compare Value and Value"},
		{"holder not comparable", `extern "C" type Tagged struct { value: Value, }
fn Bad(a: Tagged, b: Tagged) bool { return a == b }`, "cannot compare Tagged and Tagged"},
		{"member read and write", `fn Good(value: ref mut Value) c::int { value.real = 2.0
return value.whole }`, ""},
		{"members are one place", `fn Two(a: ref mut c::int, b: ref mut c::double) void { discard a
discard b }
fn Bad(value: ref mut Value) void { Two(ref mut value.whole, ref mut value.real) }`, "borrow"},
		{"struct fields are not", `extern "C" type Pair struct { whole: c::int, real: c::double, }
fn Two(a: ref mut c::int, b: ref mut c::double) void { discard a
discard b }
fn Good(value: ref mut Pair) void { Two(ref mut value.whole, ref mut value.real) }`, ""},
		{"no known value of another member", `fn Good(value: ref mut Value) bool { value.whole = 1
value.real = 0.0
return value.whole == 1 }`, ""},
		{"native member", `extern "C" type Bad union { text: string, }`, "which has no C representation there"},
		{"no members", `extern "C" type Bad union { }`, "has no fields"},
		{"static value", `static let Start: Value := Value { whole: 1 }`, "the C union Value has no compile-time value"},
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
