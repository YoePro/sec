package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

func layoutModifierSpellings(modifiers []*ast.LayoutModifier) []string {
	spellings := make([]string, 0, len(modifiers))
	for _, modifier := range modifiers {
		spellings = append(spellings, modifier.String())
	}
	return spellings
}

// Rules:
//   - rules/foundations/grammar.md — "Struct type declaration", § 19(1)
//   - rules/declarations/struct.md — § 15A(1)
func TestStructLayoutModifiersParseOnTypeAndFields(t *testing.T) {
	result := New(lexer.New("type Message struct pack(1) minAlign(8) {\n" +
		"    kind: byte,\n" +
		"    value: uint32 minAlign(8) `json:\"value\"`,\n" +
		"    checksum: uint16 byteOffset(2 * 8),\n" +
		"}\n")).Parse()
	if len(result.Diagnostics) != 0 {
		t.Fatalf("valid layout modifiers produced diagnostics: %+v", result.Diagnostics)
	}
	structType := result.Program.Statements[0].(*ast.TypeDeclStatement).StructType
	if got := strings.Join(layoutModifierSpellings(structType.LayoutModifiers), " "); got != "pack(1) minAlign(8)" {
		t.Fatalf("type modifiers = %q", got)
	}
	if len(structType.Fields) != 3 {
		t.Fatalf("fields = %d, want 3", len(structType.Fields))
	}
	value := structType.Fields[1]
	if got := strings.Join(layoutModifierSpellings(value.LayoutModifiers), " "); got != "minAlign(8)" {
		t.Fatalf("value modifiers = %q", got)
	}
	if len(value.Tags) != 1 || value.Tags[0].Key != "json" {
		t.Fatalf("modifier lost the following tag: %+v", value.Tags)
	}
	checksum := structType.Fields[2]
	if got := strings.Join(layoutModifierSpellings(checksum.LayoutModifiers), " "); got != "byteOffset((2 * 8))" && got != "byteOffset(2 * 8)" {
		t.Fatalf("checksum modifiers = %q", got)
	}
	if checksum.LayoutModifiers[0].Token.Line != 4 || checksum.LayoutModifiers[0].EndToken.Type != lexer.RPAREN {
		t.Fatalf("modifier span not retained: %+v", checksum.LayoutModifiers[0])
	}
}

// An unknown name in a modifier position is kept for Sema; a missing comma
// before a field on a later line still recovers as a missing separator.
//
// Rules:
//   - rules/foundations/grammar.md — § 19(1)
//   - rules/compiler/parser_recovery.md — "Missing comma"
func TestStructLayoutModifierRecoveryKeepsFields(t *testing.T) {
	result := New(lexer.New("type R struct align(4) {\n" +
		"    a: int32 offset(0)\n" +
		"    b: int32,\n" +
		"}\n")).Parse()
	structType := result.Program.Statements[0].(*ast.TypeDeclStatement).StructType
	if structType == nil || len(structType.LayoutModifiers) != 1 || structType.LayoutModifiers[0].Name != "align" {
		t.Fatalf("unknown type modifier not retained: %+v", structType)
	}
	if len(structType.Fields) != 2 || structType.Fields[1].Name.Value != "b" {
		t.Fatalf("recovery lost fields: %+v", structType.Fields)
	}
	if len(structType.Fields[0].LayoutModifiers) != 1 || structType.Fields[0].LayoutModifiers[0].Name != "offset" {
		t.Fatalf("unknown field modifier not retained: %+v", structType.Fields[0].LayoutModifiers)
	}
	if len(result.Diagnostics) != 1 || result.Diagnostics[0].ID != compilerdiagnostics.ParserMissingToken {
		t.Fatalf("want only the missing-comma diagnostic: %+v", result.Diagnostics)
	}
}

// Rules:
//   - rules/foundations/grammar.md — § 19(1)
func TestStructLayoutModifierWithoutParenthesesIsDiagnosed(t *testing.T) {
	result := New(lexer.New("type R struct pack minAlign(4) {\n    a: int32,\n}\n")).Parse()
	if len(result.Diagnostics) != 1 || !strings.Contains(result.Diagnostics[0].Message, "expected '(' after struct layout modifier \"pack\"") {
		t.Fatalf("diagnostics = %+v", result.Diagnostics)
	}
	structType := result.Program.Statements[0].(*ast.TypeDeclStatement).StructType
	if structType == nil || len(structType.LayoutModifiers) != 2 || len(structType.Fields) != 1 {
		t.Fatalf("recovery lost modifiers or body: %+v", structType)
	}
}

// Rules:
//   - rules/foundations/grammar.md — § 19(1)
//   - rules/foundations/attributes.md — § 1(4)
func TestLayoutAttributeSpellingPointsAtInlineModifier(t *testing.T) {
	result := New(lexer.New("@pack(1)\ntype R struct {\n    a: int32,\n}\n")).Parse()
	found := false
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == compilerdiagnostics.UnknownAttribute && strings.Contains(diagnostic.Message, "`struct pack(N) {`") {
			found = true
		}
	}
	if !found {
		t.Fatalf("@pack did not point at the inline modifier: %+v", result.Diagnostics)
	}
}
