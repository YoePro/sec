package sema

import (
	"strings"
	"testing"

	"sec/internal/formatter"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// foreignFindings lists what the parser and Sema report for one source on
// x86-64 with the System V C ABI.
// Rules: rules/platform/ffi.md — §§ 51–53.
func foreignFindings(source string) []string {
	p := parser.New(lexer.New(source))
	result := p.Parse()
	findings := append([]string(nil), p.Errors()...)
	if result.HasErrors {
		return findings
	}
	analyzer := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: 64, CABI: layout.CModelSysVX8664})
	for _, found := range analyzer.Analyze(result.Program) {
		findings = append(findings, found.Message)
	}
	return findings
}

// One row per rejection the parser and Sema owe a foreign interface, and per
// accepted form next to it. An empty message accepts the source.
// Rules: rules/platform/ffi.md — §§ 2–5, 9, 11–13, 15–27, 41–53.
func TestForeignInterfaceConformance(t *testing.T) {
	for _, test := range []struct{ name, source, message string }{
		{"a body", `extern "C" fn f() c::int { return 1 }`, `extern function declarations may not have a Sec body`},
		{"unknown convention", `extern "D" fn f() c::int`, `unknown extern ABI "D"`},
		{"empty convention", `extern "" fn f() c::int`, `unknown extern ABI ""`},
		{"varargs system", `unsafe extern "system" fn f(x: c::int, ...) c::int`, `requires an extern "C" declaration`},
		{"varargs safe", `extern "C" fn f(x: c::int, ...) c::int`, `C variadic declaration must be unsafe extern`},
		{"varargs nonfinal", `unsafe extern "C" fn f(..., x: c::int) c::int`, `must be last in the parameter list`},
		{"varargs without a fixed parameter", `unsafe extern "C" fn f(...) c::int`, ""},
		{"capitalized prefix", `extern "C" fn f(x: C::int) c::int`, `the C:: qualification was removed`},
		{"whitespace around ::", `extern "C" fn f(x: c :: int) c::int`, `no whitespace inside or around ::`},
		{"== null", `fn F(p: RawPtr[int]) void { unsafe { if p == null { return } } }`, `use is null`},
		{"!= null", `fn F(p: RawPtr[int]) void { unsafe { if p != null { return } } }`, `use is null`},
		{"flex first", `extern "C" type T struct { a: c::flex[byte], b: c::int }`, `must be the final field of an extern "C" struct`},
		{"flex only", `extern "C" type T struct { a: c::flex[byte] }`, `C requires a named field before it`},
		{"flex union", `extern "C" type T union { a: c::int, b: c::flex[byte] }`, `is a C union`},
		{"zero bitfield", `extern "C" type T struct { a: c::uint bit[0], b: c::int }`, `has zero width`},
		{"foreign alias", `extern "C" type T = c::int`, `only a struct, a union or an enum`},
		{"extern type system", `extern "system" type T struct { a: c::int }`, `write extern "C" type`},
		{"extern let", `extern "C" let x: c::int`, `expected next token to be "FN"`},
		{"unsafe call", `unsafe extern "C" fn f() c::int
fn F() void { discard f() }`, `calling unsafe extern function f requires unsafe`},
		{"null outside", `fn F() void { let p: RawPtr[int] := null
discard p }`, `only inside an unsafe context`},
		{"null non-ptr", `fn F(x: int) void { unsafe { if x is null { return } } }`, `requires a RawPtr[T] subject`},
		{"string", `extern "C" fn f(x: string) void`, `Sec string has no implicit C string representation`},
		{"struct", `type Point struct { x: int32 }
extern "C" fn f(p: Point) void`, `ordinary Sec struct has no explicit foreign representation`},
		{"incomplete type by value", `extern "C" type Session struct
extern "C" fn f(c: Session) void`, `incomplete`},
		{"incomplete type returned", `extern "C" type Session struct
extern "C" fn f() Session`, `incomplete`},
		{"ref ret", `extern "C" fn f() ref c::int`, `returns foreign pointers as RawPtr[T]`},
		{"ref field", `extern "C" type T struct { p: ref c::int }`, `has no C representation there`},
		{"bit addr", `extern "C" type T struct { a: c::uint bit[3] }
fn F(t: ref mut T) void { let r := ref t.a
discard r }`, `is not independently addressable`},
		{"native callable", `extern "C" fn f(cb: fn(int32) int32) void`, `do not cross a C ABI`},
		{"capture", `extern "C" fn f(cb: c::fn(int32) int32) void
fn F(k: int32) void { f(c::callback(capture(k) fn(x: int32) int32 { return k })) }`, `capturing callable cannot be adapted`},
		{"vararg string", `unsafe extern "C" fn f(x: c::int, ...) c::int
fn F() void { unsafe { discard f(1, "a") } }`, `C variadic argument is not ABI-representable`},
		{"i256", `extern "C" fn f(x: int256) void`, `no C ABI model of the selected target supports int256`},
		{"closed enum", `type E enum { A, B }
extern "C" fn f(x: E) void`, `a closed Sec enum is not a C enum`},
		{"generic fn", `extern "C" fn f<T>(x: T) void`, `expected next token to be "LPAREN"`},
		{"generic struct", `extern "C" type T<U> struct { a: U }`, `only a struct, a union or an enum`},
		{"unknown c", `extern "C" fn f(x: c::nosuch) void`, `not a compiler-known fundamental C ABI type`},
		{"unknown ns", `extern "C" fn f(x: c::stddef::size_t) void`, `no C binding environment defines it`},
		{"slice", `extern "C" fn f(x: ref byte[]) void`, `no C representation`},
		{"list", `extern "C" fn f(x: byte[]) void`, `native Sec collection`},
		{"option", `extern "C" fn f(x: Option[int32]) void`, `Option has no C representation`},
		{"ref mut ret", `extern "C" fn f() ref mut c::int`, `returns foreign pointers as RawPtr[T]`},
		{"a local named c", `fn F() void { let c := 1
let x: c::int := 2
discard c
discard x }`, ""},
		{"fnptr null call", `extern "C" fn g() c::fn(int32) int32
fn F() void { unsafe { let h := g()
discard h(1) } }`, `may be null here`},
		{"convert implicit", `fn F(x: int) c::int { return x }`, `must return c::int, got int`},
		{"explicit conversion", `fn F(x: c::int) int { return int(x) }`, ""},
		{"fixed array param", `extern "C" fn f(x: int32[4]) void`, `not passed or returned by value`},
		{"unwinding convention", `extern "C-unwind" fn f() void`, `unknown extern ABI "C-unwind"`},
		{"trusted effect", `@noAlloc
extern "C" fn f() void
@noAlloc fn F() void { f() }`, ""},
		{"effect missing", `extern "C" fn f() void
@noAlloc fn F() void { f() }`, `does not satisfy @noAlloc`},
		{"decimal", `extern "C" fn f(x: decimal) void`, `decimal has no C ABI representation`},
		{"c::bool", `extern "C" fn f(x: c::bool) c::bool`, ""},
		{"untyped address", `extern "C" fn f(x: RawPtr[void]) void`, ""},
		{"bitfield too wide", `extern "C" type T struct { a: c::uchar bit[9] }`, `is more than c::uchar holds`},
	} {
		t.Run(test.name, func(t *testing.T) {
			findings := foreignFindings("module main\n\n" + test.source + "\n")
			switch {
			case test.message == "" && len(findings) != 0:
				t.Errorf("rejected: %q", findings)
			case test.message != "" && !strings.Contains(strings.Join(findings, "\n"), test.message):
				t.Errorf("got %q, want %q", findings, test.message)
			}
		})
	}
}

// Every form the parser must support is accepted together, and formatting
// keeps the program and its `::`.
// Rules: rules/platform/ffi.md — § 51; rules/tooling/formatting.md.
func TestForeignInterfaceForms(t *testing.T) {
	forms := `module main

extern "C" type Point struct { x: c::int, y: c::int }
extern "C" type Session struct
extern "C" type Value union { whole: c::int, part: c::short }
extern "C" type Color enum { Red = 1, Green = 2 }
extern "C" type Flags struct { mode: c::uint bit[3], _: c::uint bit[5], rest: c::flex[byte] }

extern "C" fn open() RawPtr[Session]
extern "C" fn move(point: Point, color: Color, value: ref mut Value) Point
extern "C" fn each(callback: c::fn(c::int) c::int) void
extern "system" fn beep(tone: c::uint) c::int
extern "Sec" fn native(value: int) int
unsafe extern "C" fn log(format: RawPtr[c::char], ...) c::int

fn Twice(value: c::int) c::int { return value }

fn Use(flags: ref Flags) void {
    each(c::callback(Twice))
    unsafe {
        let session := open()
        if session is null { return }
        if session is not null { discard log(null, flags.mode) }
    }
}
`
	if findings := foreignFindings(forms); len(findings) != 0 {
		t.Fatal(findings)
	}
	format := func(source string) string {
		return formatter.Format(formatter.Source{Text: source}, formatter.Options{}).Text
	}
	formatted := format(forms)
	if findings := foreignFindings(formatted); len(findings) != 0 {
		t.Errorf("formatted: %v", findings)
	}
	if again := format(formatted); again != formatted || strings.Count(formatted, "::") != strings.Count(forms, "::") {
		t.Errorf("formatting is not stable:\n%s", again)
	}
}
