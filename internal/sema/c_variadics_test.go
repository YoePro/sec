package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A C variadic declaration is unsafe extern "C", and each extra argument
// already has a C type; everything else names the argument and the remedy.
//
// Rules:
//   - rules/platform/ffi.md — §§ 26–27, 51–53
func TestCVariadicDeclarationsAndArguments(t *testing.T) {
	const declared = "unsafe extern \"C\" fn log(format: RawPtr[c::char], ...) c::int\n"
	call := func(parameters, arguments string) string {
		return declared + "fn F(" + parameters + ") void {\n    unsafe {\n        discard log(" + arguments + ")\n    }\n}"
	}
	for _, source := range []string{
		declared,
		// C23 needs no fixed parameter (owner decision 2026-12-22).
		"unsafe extern \"C\" fn log(...) c::int\nfn F(a: c::int) void {\n    unsafe {\n        discard log()\n        discard log(a, a)\n    }\n}",
		call("f: RawPtr[c::char]", "f"),
		call("f: RawPtr[c::char], a: c::int, b: c::float, c: c::bool", "f, a, b, c"),
		call("f: RawPtr[c::char], a: int32", "f, c::int(a), f, c::double(2.5)"),
	} {
		if errors := analyzeForeignDeclaration(t, source); len(errors) != 0 {
			t.Errorf("%s\nerrors = %v, want none", source, errors)
		}
	}
	for source, want := range map[string]string{
		"extern \"C\" fn log(format: RawPtr[c::char], ...) c::int":                "C variadic declaration must be unsafe extern",
		call("f: RawPtr[c::char], a: int32", "f, a"):                              "argument 2 to log is int32; a Sec scalar has no C type",
		call("f: RawPtr[c::char]", "f, 42"):                                       "argument 2 to log is int; a Sec scalar",
		call("f: RawPtr[c::char], s: string", "f, s"):                             "Sec string has no implicit C string",
		call("f: RawPtr[c::char], a: ref c::int", "f, a"):                         "references are not passed through C varargs",
		call("f: RawPtr[c::char]", "f, null"):                                     "an untyped null has no target pointer type",
		call("f: RawPtr[c::char], a: c::int[2]", "f, a..."):                       "spread does not apply to C varargs",
		call("f: RawPtr[c::char], a: Header", "f, a"):                             "ordinary Sec struct",
		call("f: RawPtr[c::char], a: Option[c::int]", "f, a"):                     "Option has no C representation",
		declared + "fn F() void {\n    unsafe {\n        discard log()\n    }\n}": "expects at least 1 arguments, got 0",
	} {
		errors := analyzeForeignDeclaration(t, source)
		if len(errors) != 1 || !strings.Contains(errors[0].Message, want) {
			t.Errorf("%s\nerrors = %v, want one containing %q", source, errors, want)
			continue
		}
		if !strings.Contains(want, "expects") && errors[0].ID != diagnostics.IllegalForeignType {
			t.Errorf("%q has ID %s", errors[0].Message, errors[0].ID)
		}
	}
}
