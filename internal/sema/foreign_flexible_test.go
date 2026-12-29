package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Rules: rules/platform/ffi.md — §§ 22, 45, 53; rules/memory/raw_pointers.md — § 17.
func TestForeignFlexibleArrays(t *testing.T) {
	const prelude = `extern "C" type Packet struct { length: c::int, data: c::flex[byte], }
`
	invalid, access, illegal := diagnostics.InvalidFlexibleArray, diagnostics.FlexibleArrayAccess, diagnostics.IllegalForeignType
	for _, test := range []struct{ name, source, code, want string }{
		{"address through a reference", `fn Good(p: ref Packet) byte { unsafe { return p.data.Ptr.Offset(3).Read() } }`, "", ""},
		{"address through a raw pointer", `fn Good(p: RawPtr[Packet]) byte { unsafe { let r := p.AsRef
return r.data.Ptr.Read() } }`, "", ""},
		{"header value", `fn Good(p: Packet) Packet { return Packet { p..., length: 2 } }`, "", ""},
		{"by address across C", `extern "C" fn Next(p: ref mut Packet) RawPtr[Packet]`, "", ""},
		{"elements of a C struct", `extern "C" type P struct { n: c::int, d: c::flex[Q], }
extern "C" type Q struct { a: c::int, }`, "", ""},
		{"not final", `extern "C" type Bad struct { n: c::int, d: c::flex[byte], m: c::int, }`, invalid, `must be the final field of an extern "C" struct`},
		{"only field", `extern "C" type Bad struct { d: c::flex[byte], }`, invalid, "C requires a named field before it"},
		{"native struct", `type Bad struct { n: int, d: c::flex[byte], }`, invalid, `Bad is not declared extern "C"`},
		{"union", `extern "C" type Bad union { n: c::int, d: c::flex[byte], }`, invalid, "Bad is a C union"},
		{"native elements", `extern "C" type Bad struct { n: c::int, d: c::flex[string], }`, invalid, "elements of type string"},
		{"flexible elements", `extern "C" type Bad struct { n: c::int, d: c::flex[Packet], }`, invalid, "elements of type Packet"},
		{"parameter type", `fn Bad(d: c::flex[byte]) void { discard d }`, invalid, "describes only the final field"},
		{"type argument", `fn Bad(d: RawPtr[c::flex[byte]]) void { discard d }`, invalid, "describes only the final field"},
		{"inside a C struct", `extern "C" type Bad struct { p: Packet, }`, illegal, "used only through its address"},
		{"inside a C array", `extern "C" type Bad struct { p: Packet[2], }`, illegal, "used only through its address"},
		{"by value to C", `extern "C" fn Bad(p: Packet) void`, illegal, "used only through its address"},
		{"by value from C", `extern "C" fn Bad() Packet`, illegal, "used only through its address"},
		{"read", `fn Bad(p: ref Packet) void { let d := p.data
discard d }`, access, "has no known number of elements"},
		{"borrow", `fn Bad(p: ref Packet) void { let d := ref p.data
discard d }`, access, "has no known number of elements"},
		{"index", `fn Bad(p: ref Packet) byte { return p.data[0] }`, access, "has no known number of elements"},
		{"length", `fn Bad(p: ref Packet) uint { return p.data.Len }`, access, "has no known number of elements"},
		{"assign", `fn Bad(p: ref mut Packet) void { p.data = [] }`, access, "has no known number of elements"},
		{"literal", `fn Bad() Packet { return Packet { length: 1, data: [] } }`, access, "a value of Packet holds no elements"},
		{"address in a value", `fn Bad(p: Packet) byte { unsafe { return p.data.Ptr.Read() } }`, access, "p is a value"},
		{"compare", `fn Bad(p: Packet, q: Packet) bool { return p == q }`, "S1019", "cannot compare Packet and Packet"},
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
