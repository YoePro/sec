package sema

import (
	"strings"
	"testing"
)

const genericSelfTypes = `
enum State[T] {
    Idle = 3,
    Busy = 5,
}
enum Other[T] {
    Idle,
}
type Pair[T] struct {
    first: T,
}
fn Look[T](p: ref Pair[T]) bool {
    discard p
    return true
}
fn OnlyInt(p: ref Pair[int]) bool {
    discard p
    return true
}
`

// `self` of a generic implementation is the instance of the implementation's
// own parameters, and a match over a generic enum names its cases through the
// bare enum name.
// Rules: rules/declarations/generics.md — §§ 8, 14, 17;
// rules/declarations/impl.md — implicit receiver;
// rules/control-flow/flowcontrol_match.md — §§ 8, 26;
// rules/platform/ffi.md — § 19 (a closed Sec enum is not a C enum).
func TestGenericSelfAndEnumPatterns(t *testing.T) {
	for _, test := range []struct{ name, source, want string }{
		{"enum self", "impl State[T] {\n    fn IsBusy() bool {\n        return self == State[T].Busy\n    }\n}\n", ""},
		{"enum self in a property", "impl State[T] {\n    property Busy2: bool {\n        get {\n            return self == State[T].Busy\n        }\n    }\n}\n", ""},
		{"enum self with another instance", "impl State[T] {\n    fn IsBusy() bool {\n        return self == State[int].Busy\n    }\n}\n", "cannot compare State[T] and State[int]"},
		{"struct self", "impl Pair[T] {\n    fn Seen() bool {\n        return Look(ref self)\n    }\n}\n", ""},
		{"struct self as one instance", "impl Pair[T] {\n    fn Seen() bool {\n        return OnlyInt(ref self)\n    }\n}\n", "Pair[int]"},
		{"bare enum pattern", "fn Name(s: State[int]) int {\n    return match s {\n        State.Idle => 1\n        Busy => 2\n    }\n}\n", ""},
		{"pattern of another enum", "fn Name(s: State[int]) int {\n    return match s {\n        Other.Idle => 1\n        _ => 2\n    }\n}\n", "Other"},
		{"generic enum to C", "unsafe extern \"C\" fn abs(n: State[bool]) c::int\n", "State[bool], which cannot cross the C ABI boundary: a closed Sec enum"},
		{"generic enum in a callback", "fn Next(s: State[int]) State[int] {\n    return s\n}\nfn Use() void {\n    let f := c::callback(Next)\n    discard f\n}\n", "State[int], which cannot cross the C ABI boundary: a closed Sec enum"},
	} {
		t.Run(test.name, func(t *testing.T) {
			errors := analyzeForeignDeclaration(t, genericSelfTypes+test.source)
			if test.want == "" {
				if len(errors) != 0 {
					t.Fatalf("unexpected errors: %v", errors)
				}
				return
			}
			if len(errors) == 0 || !strings.Contains(errors[0].Message, test.want) {
				t.Fatalf("want an error with %q, got %v", test.want, errors)
			}
		})
	}
}
