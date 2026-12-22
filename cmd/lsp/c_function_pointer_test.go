package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Hover shows the C signature of a function pointer and of the callback made
// from a Sec function; signature help follows a call through the pointer.
// Rules: rules/platform/ffi.md — §§ 24–26; rules/tooling/lsp.md — "Hover", "Signature help".
func TestCFunctionPointerTooling(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	text := "module main\n\nfn Twice(value: c::int) c::int {\n    return value * 2\n}\n\nfn Print(print: c::fn(RawPtr[c::char], ...) c::int, text: RawPtr[c::char]) void {\n    unsafe {\n        if print is not null {\n            discard print(text, 1, 2)\n        }\n    }\n}\n\nfn main() int {\n    let made := c::callback(Twice)\n    discard made(4)\n    return 0\n}\n"
	for site, want := range map[string]string{"made(4": "c::fn(c::int) c::int", "print(text": "c::fn(RawPtr[c::char], ...) c::int"} {
		value, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, site)+1))
		if !ok || !strings.Contains(value.Contents.Value, want) {
			t.Errorf("hover at %s = %v %q", site, ok, value.Contents.Value)
		}
	}
	help, ok := signatureHelpForSource(uri, text, offsetPosition(text, strings.Index(text, "4)")))
	if !ok || len(help.Signatures) != 1 || !strings.Contains(help.Signatures[0].Label, "c::fn(c::int) c::int") {
		t.Errorf("signature help = %v %+v", ok, help)
	}
	help, ok = signatureHelpForSource(uri, text, offsetPosition(text, strings.Index(text, "1, 2)")+3))
	if !ok || len(help.Signatures) != 1 || !strings.Contains(help.Signatures[0].Label, "...") || help.ActiveParameter != 1 {
		t.Errorf("variadic signature help = %v %+v", ok, help)
	}
}
