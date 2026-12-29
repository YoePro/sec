package main

import (
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/parser"
)

// Rules: rules/platform/ffi.md — §§ 15–17, 19, 20, 22; rules/tooling/lsp.md — "Hover".
func TestForeignStructHover(t *testing.T) {
	text := "module main\n\nextern \"C\" type Point struct {\n    x: c::int,\n}\n\nextern \"C\" type Session struct\n\nextern \"C\" type Color enum {\n    Red = 1,\n}\n\nextern \"C\" type Value union {\n    whole: c::int,\n    part: c::short,\n}\n\nextern \"C\" type Flags struct {\n    mode: c::int bit[3],\n    rest: c::flex[byte],\n}\n\nfn Read(value: ref Value) c::short {\n    return value.part\n}\n\nfn main() int {\n    return 0\n}\n"
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for anchor, want := range map[string]string{"Point struct": "C struct: fields are placed", "Session struct": "Incomplete C struct", "Color enum": "Domain: open C enum",
		"Value union": "C union: the members share one storage", "part: c::short": "Foreign union access", "part\n}": "Foreign union access",
		"rest: c::flex": "field rest: c::flex[byte]\n```\n\nC flexible-array member",
		"mode: c::int":  "field mode: c::int bit[3]\n```\n\nC bitfield: placed as the C compiler of the target places it, and not independently addressable. Holds -4 to 3."} {
		hover, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, anchor)+1))
		if !ok || !strings.Contains(hover.Contents.Value, want) {
			t.Errorf("hover on %s = %q (found %v), want %q", anchor, hover.Contents.Value, ok, want)
		}
	}
}

// Rules: rules/foundations/attributes.md — attribute targets.
func TestForeignTypeIsATypeForAttributes(t *testing.T) {
	for source, want := range map[string]parser.AttributeTarget{
		"module main\n\n@\nextern \"C\" type Handle struct { a: c::int, }\n": parser.AttributeTargetType,
		"module main\n\n@\nextern \"C\" fn open() c::int\n":                  parser.AttributeTargetExtern,
	} {
		target, ok := attributeTargetAfter(source, strings.Index(source, "@")+1)
		if !ok || target != want {
			t.Errorf("target = %v (%v), want %v for %q", target, ok, want, source)
		}
	}
}
