package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// `bit` stays an ordinary name wherever no `[` follows it.
// Rules: rules/platform/ffi.md — § 20; rules/foundations/grammar.md — § 35(5).
func TestBitfieldWidths(t *testing.T) {
	result := New(lexer.New("extern \"C\" type Flags struct {\n" +
		"    mode: c::uint bit[2 + 1],\n" +
		"    _: c::uint bit[0],\n" +
		"    bit: c::uint `key:\"value\"`,\n" +
		"}\n")).Parse()
	if len(result.Diagnostics) != 0 {
		t.Fatalf("valid bitfields produced diagnostics: %+v", result.Diagnostics)
	}
	fields := result.Program.Statements[0].(*ast.TypeDeclStatement).StructType.Fields
	if len(fields) != 3 || fields[0].Bitfield == nil || fields[0].Bitfield.String() != "bit[(2 + 1)]" ||
		fields[1].Name.Value != "_" || fields[1].Bitfield.String() != "bit[0]" || fields[2].Name.Value != "bit" || fields[2].Bitfield != nil {
		t.Fatalf("wrong fields: %+v", fields)
	}
	result = New(lexer.New("extern \"C\" type Bad struct {\n    _: c::uint,\n}\n")).Parse()
	if len(result.Diagnostics) != 1 || !strings.Contains(result.Diagnostics[0].Message, "bitfield") {
		t.Fatalf("an unnamed field without a width gave %+v", result.Diagnostics)
	}
}
