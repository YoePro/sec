package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Hover and signature help show the bare `...` of a C variadic declaration
// and count every extra argument to it.
// Rules: rules/platform/ffi.md — § 26; rules/tooling/lsp.md — "Hover", "Signature help".
func TestCVariadicTooling(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	text := "module main\n\nunsafe extern \"C\" fn printf(format: RawPtr[c::char], ...) c::int\n\nfn show(p: RawPtr[c::char], n: c::int) void {\n    unsafe {\n        discard printf(p, n, n)\n    }\n}\n"
	const label = "fn printf(format: RawPtr[c::char], ...) c::int"
	value, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, "printf(p")+1))
	if !ok || !strings.Contains(value.Contents.Value, label) {
		t.Fatalf("hover = %v %q", ok, value.Contents.Value)
	}
	help, ok := signatureHelpForSource(uri, text, offsetPosition(text, strings.Index(text, "n, n)")+4))
	if !ok || len(help.Signatures) != 1 || help.Signatures[0].Label != label || help.ActiveParameter != 1 || len(help.Signatures[0].Parameters) != 2 {
		t.Fatalf("signature help = %v %+v", ok, help)
	}
}
