package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A C function pointer is its own type: it is called only where it is known
// not to be null, and only an environment-free callable with a C signature
// becomes one.
// Rules: rules/platform/ffi.md — §§ 24, 25, 26, 52, 53.
func TestCFunctionPointersAndCallbacks(t *testing.T) {
	const prelude = `module main
unsafe extern "C" fn Sort(base: RawPtr[void], count: c::ulong, size: c::ulong, compare: c::fn(RawPtr[void], RawPtr[void]) c::int) void
extern "C" fn Log(format: RawPtr[c::char]) c::int
fn OnValue(value: c::int) c::int {
    return value
}
fn OnText(value: string) void {
    discard value
}
fn OnRef(value: ref c::int) void {
    discard value
}
fn Overloaded(value: c::int) c::int {
    return value
}
fn Overloaded(value: c::double) c::double {
    return value
}
unsafe fn Dangerous(value: c::int) c::int {
    return value
}
`
	tests := []struct {
		name, source, want, message string
	}{
		{"callback and call", `fn F() c::int {
    let callback := c::callback(OnValue)
    return callback(c::int(3))
}`, "", ""},
		{"direct call of the adapter", `fn F() c::int {
    return c::callback(OnValue)(c::int(3))
}`, "", ""},
		{"parameter with test", `fn F(callback: c::fn(c::int) c::int) c::int {
    unsafe {
        if callback is not null {
            return callback(c::int(1))
        }
    }
    return c::int(0)
}`, "", ""},
		{"early return", `fn F(callback: c::fn(c::int) c::int) c::int {
    unsafe {
        if callback is null {
            return c::int(0)
        }
        return callback(c::int(1))
    }
}`, "", ""},
		{"argument and return", `fn Make() c::fn(c::int) c::int {
    return c::callback(OnValue)
}
fn Take(callback: c::fn(c::int) c::int) void {
    discard callback
}
fn F() void {
    Take(Make())
    Take(c::callback(OnValue))
}`, "", ""},
		{"declared type as argument", `type Handler c::fn(c::int) c::int
fn Take(handler: Handler) void {
    discard handler
}
fn F() void {
    Take(c::callback(OnValue))
}`, "", ""},
		{"stored pointer needs the declared type", `type Handler c::fn(c::int) c::int
fn Take(handler: Handler) void {
    discard handler
}
fn F() void {
    let plain := c::callback(OnValue)
    Take(plain)
}`, "", "must be Handler, got c::fn(c::int) c::int"},
		{"overload by wanted type", `fn F() void {
    let callback: c::fn(c::double) c::double := c::callback(Overloaded)
    callback(c::double(1.0))
}`, "", ""},
		{"lambda", `fn F() void {
    let callback := c::callback(fn(value: c::int) c::int { return value })
    callback(c::int(1))
}`, "", ""},
		{"null value", `fn F() c::fn() void {
    unsafe {
        let none: c::fn() void := null
        return none
    }
}`, "", ""},
		{"variadic", `fn F(log: c::fn(RawPtr[c::char], ...) c::int, text: RawPtr[c::char]) void {
    unsafe {
        if log is not null {
            log(text, c::int(1), c::double(2.0))
        }
    }
}`, "", ""},
		{"no proof", `fn F(callback: c::fn(c::int) c::int) c::int {
    return callback(c::int(1))
}`, diagnostics.ForeignFunctionPointerMayBeNull, "callback may be null here"},
		{"no proof inside unsafe", `fn F(callback: c::fn(c::int) c::int) c::int {
    unsafe {
        return callback(c::int(1))
    }
}`, diagnostics.ForeignFunctionPointerMayBeNull, "callback may be null here"},
		{"wrong argument", `fn F() void {
    let callback := c::callback(OnValue)
    callback(1.5)
}`, "", "argument 1 must be c::int"},
		{"argument count", `fn F() void {
    let callback := c::callback(OnValue)
    callback()
}`, "", "C function pointer expects 1 arguments, got 0"},
		{"null test outside unsafe", `fn F(callback: c::fn(c::int) c::int) bool {
    return callback is null
}`, diagnostics.NullOutsideUnsafe, "is null"},
		{"native function as pointer", `fn F() void {
    let callback: c::fn(c::int) c::int := OnValue
    callback(c::int(1))
}`, "", "c::fn(c::int) c::int"},
		{"pointer as native function", `fn F() void {
    let callback: fn(c::int) c::int := c::callback(OnValue)
    callback(c::int(1))
}`, "", "c::fn(c::int) c::int"},
		{"native function in extern", `extern "C" fn Bad(callback: fn(c::int) void) void`, diagnostics.IllegalForeignType, "native Sec callable values"},
		{"Sec type in signature", `fn F(callback: c::fn(string) void) void {
}`, diagnostics.IllegalForeignType, "parameter 1 has type string"},
		{"Sec string callback", `fn F() void {
    let callback := c::callback(OnText)
}`, diagnostics.InvalidForeignCallback, "parameter 1 has type string"},
		{"reference callback", `fn F() void {
    let callback := c::callback(OnRef)
}`, diagnostics.InvalidForeignCallback, "cannot receive a safe reference"},
		{"allocating callback", `fn Label(value: c::int) c::int {
    let text := "value " + int32(value).ToString()
    return c::int(int32(len(text)))
}
fn Indirect(value: c::int) c::int {
    return Label(value)
}
fn F() void {
    let callback := c::callback(Indirect)
}`, diagnostics.InvalidForeignCallback, "cannot adapt Indirect: it needs an allocation context, and a C caller provides none"},
		{"allocating lambda callback", `fn F() void {
    let callback := c::callback(fn(value: c::int) c::int {
        let text := "value " + int32(value).ToString()
        return c::int(int32(len(text)))
    })
}`, diagnostics.InvalidForeignCallback, "needs an allocation context"},
		{"variadic pointer without fixed parameter", `fn F(log: c::fn(...) c::int) void {
    unsafe {
        if log is not null {
            log(c::int(1))
        }
    }
}`, "", ""},
		{"pointer equality", `fn F(left: c::fn(c::int) c::int, right: c::fn(c::int) c::int) bool {
    return left == right
}`, "", "cannot compare c::fn(c::int) c::int"},
		{"capturing", `fn F(offset: c::int) void {
    let callback := c::callback(capture(offset) fn(value: c::int) c::int { return offset })
}`, diagnostics.InvalidForeignCallback, "capturing callable cannot be adapted with c::callback in Sec 0.1"},
		{"unknown callable", `fn F(callable: fn(c::int) c::int) void {
    let callback := c::callback(callable)
}`, diagnostics.InvalidForeignCallback, "known at compile time"},
		{"mutable callable", `fn F(callable: mut fn(c::int) c::int) void {
    let callback := c::callback(callable)
}`, diagnostics.InvalidForeignCallback, "cannot be adapted"},
		{"unsafe callable", `fn F() void {
    unsafe {
        let callback := c::callback(Dangerous)
    }
}`, diagnostics.UnsafeFunctionValueMismatch, "Dangerous"},
		{"not a callable", `fn F() void {
    let callback := c::callback(3)
}`, diagnostics.InvalidForeignCallback, "adapts a Sec callable"},
		{"variadic outside unsafe", `fn F(log: c::fn(c::int, ...) c::int) void {
    unsafe {
        if log is null {
            return
        }
    }
    log(c::int(1))
}`, diagnostics.ForeignFunctionPointerMayBeNull, "log may be null here"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			errors := analyzeForeignDeclaration(t, strings.TrimPrefix(prelude, "module main\n")+test.source)
			if test.message == "" && test.want == "" {
				if len(errors) != 0 {
					t.Fatalf("errors = %v", errors)
				}
				return
			}
			for _, diagnostic := range errors {
				if (test.want == "" || diagnostic.ID == test.want) && strings.Contains(diagnostic.Message, test.message) {
					return
				}
			}
			t.Fatalf("errors = %v, want %s %q", errors, test.want, test.message)
		})
	}
}
