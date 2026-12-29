package sema

import (
	"strings"
	"testing"
)

func analyzeForeignStructs(t *testing.T, source string) (*Analyzer, []Error) {
	t.Helper()
	return analyzeLayoutModifiers(t, "module main\n"+source)
}

const foreignStructPrelude = `type Plain struct { a: int, }
extern "C" type Session struct
extern "C" type Pair struct { a: c::int, b: c::int, }
extern "C" fn Open() RawPtr[Session]
fn Take[T](value: ref T) void { discard value }
`

// Rules: rules/platform/ffi.md — §§ 14–17, 21, 45–47.
func TestForeignStructLegality(t *testing.T) {
	for _, test := range []struct{ name, source, want string }{
		{"complete", `extern "C" type All struct { a: c::int, b: float64, p: RawPtr[Session], q: Pair, r: c::int[3], f: c::fn(Pair) c::int, }`, ""},
		{"by value", `extern "C" fn Move(p: Pair) Pair`, ""},
		{"by reference", `extern "C" fn Fill(p: ref mut Pair, s: ref Session) void`, ""},
		{"function pointer", `extern "C" fn Each(f: c::fn(Pair, RawPtr[Session]) Pair) void`, ""},
		{"string field", `extern "C" type Bad struct { a: string, }`, "field a of C struct Bad has type string"},
		{"bool field", `extern "C" type Bad struct { a: bool, }`, "Sec bool does not represent C _Bool"},
		{"reference field", `extern "C" type Bad struct { a: ref Session, }`, "a stored C pointer has no borrow that ends with the call"},
		{"slice field", `extern "C" type Bad struct { a: c::int[], }`, "an owning dynamic array is a native Sec collection"},
		{"ordinary struct field", `extern "C" type Bad struct { a: Plain, }`, "an ordinary Sec struct has no explicit foreign representation"},
		{"array of ordinary structs", `extern "C" type Bad struct { a: Plain[2], }`, "its element type Plain"},
		{"no fields", `extern "C" type Bad struct {}`, "a complete C struct has at least one"},
		{"ordinary struct parameter", `extern "C" fn Bad(p: Plain) void`, "an ordinary Sec struct has no explicit foreign representation"},
		{"incomplete parameter", `extern "C" fn Bad(s: Session) void`, "incomplete C struct Session needs its size here"},
		{"incomplete return", `extern "C" fn Bad() Session`, "incomplete C struct Session needs its size here"},
		{"incomplete C field", `extern "C" type Bad struct { a: Session, }`, "incomplete C struct Session needs its size here"},
		{"incomplete Sec field", `type Bad struct { a: Session, }`, "incomplete C struct Session needs its size here"},
		{"incomplete declared later", `type Bad struct { a: Later, }
extern "C" type Later struct`, "incomplete C struct Later needs its size here"},
		{"incomplete element", `extern "C" fn Bad(s: ref Session[2]) void`, "incomplete C struct Session needs its size here"},
		{"incomplete type argument", `fn Bad(s: Option[Session]) void { discard s }`, "incomplete C struct Session needs its size here"},
		{"named incomplete type", `type Bad Session`, "incomplete C struct Session needs its size here"},
		{"modifier without body", `extern "C" type Bad struct pack(1)`, "incomplete C struct Bad has no layout that pack could change"},
		{"construct incomplete", `fn Bad() void { let s := Session {} }`, "incomplete C struct Session needs its size here"},
		{"read incomplete", `fn Bad(s: ref Session) void { let v := *s }`, "incomplete C struct Session cannot be read as a value"},
		{"compare incomplete", `fn Bad(s: ref Session, q: ref Session) bool { return s == q }`, "cannot compare ref Session and ref Session"},
		{"size of incomplete type", `fn Bad() uint { return Session.SizeOf }`, "incomplete C struct Session has no SizeOf"},
		{"size of incomplete value", `fn Bad(s: ref Session) uint { return s.SizeOf }`, "incomplete C struct Session has no SizeOf"},
		{"inferred type argument", `fn Bad(s: ref Session) void { Take(s) }`, "incomplete C struct Session cannot be the type argument T of Take"},
		{"offset", `fn Bad() void { unsafe { let p := Open().Offset(1) } }`, "incomplete C struct Session has no size for RawPtr.Offset"},
		{"raw read", `fn Bad() void { unsafe { let p := Open()
let v := p.Read() } }`, "incomplete C struct Session has no size for RawPtr.Read"},
		{"complete construction", `fn Good() c::int { let p := Pair { a: 1, b: 2 }
return p.a }`, ""},
		{"omitted field", `fn Bad() void { let p := Pair { a: 1 } }`, `field "b" of the C struct Pair must be initialized`},
		{"no default", `fn Bad() void { let mut p: Pair }`, "because the type has no default value"},
		{"no default through a Sec struct", `type Holder struct { p: Pair, }
fn Bad() void { let h := Holder {} }`, `field "p" in struct Holder has no default value`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, problems := analyzeForeignStructs(t, foreignStructPrelude+test.source)
			text := ""
			for _, problem := range problems {
				text += problem.Error() + "\n"
			}
			if test.want == "" && text != "" || !strings.Contains(text, test.want) {
				t.Fatalf("errors = %q, want %q", text, test.want)
			}
		})
	}
}

// A written offset must be where C puts the field, and pack in C does not keep
// the alignment a nested type asks for.
// Rules: rules/platform/ffi.md — § 23; rules/declarations/struct.md — § 15A.
func TestForeignStructPlacementFollowsC(t *testing.T) {
	const block = "extern \"C\" type Block struct minAlign(16) { v: c::long_long, }\n"
	for _, test := range []struct{ name, source, want string }{
		{"packed", `extern "C" type S struct pack(1) { a: c::uchar, b: c::int, }`, ""},
		{"packed and raised", `extern "C" type S struct pack(1) minAlign(8) { a: c::uchar, b: c::int, }`, ""},
		{"raised field in packed", `extern "C" type S struct pack(1) { a: c::uchar, b: c::int minAlign(8), }`, ""},
		{"offset where C has it", `extern "C" type S struct { a: c::uchar, b: c::int byteOffset(4), }`, ""},
		{"offset elsewhere", `extern "C" type S struct { a: c::uchar, b: c::int byteOffset(8), }`, "byteOffset(8) of field b is not where C places it in S; the selected C ABI uses offset 4"},
		{"packed offset", `extern "C" type S struct pack(1) { a: c::uchar, b: c::int byteOffset(1), }`, ""},
		{"nested alignment", block + `extern "C" type S struct { a: c::uchar, b: Block, }`, ""},
		{"packed nested alignment", block + `extern "C" type S struct pack(1) { a: c::uchar, b: Block, }`, "needs 16-byte alignment for its type, which pack(1) does not keep in C"},
		{"packed nested alignment on the field", block + `extern "C" type S struct pack(1) { a: c::uchar, b: Block minAlign(16), }`, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, problems := analyzeForeignStructs(t, test.source)
			text := ""
			for _, problem := range problems {
				text += problem.Error() + "\n"
			}
			if test.want == "" && text != "" || !strings.Contains(text, test.want) {
				t.Fatalf("errors = %q, want %q", text, test.want)
			}
		})
	}
}
