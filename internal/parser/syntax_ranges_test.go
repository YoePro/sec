package parser

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Parser-owned production ranges retain actual erased grouping, attributes,
// member declarations and closing tokens without changing AST semantics.
// Rules: rules/tooling/formatter.md — §5(2–6),§25.
func TestParserSyntaxRanges(t *testing.T) {
	data, err := os.ReadFile("../../testdata/formatter/syntax_nodes/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{string(data), "\xef\xbb\xbf" + strings.ReplaceAll(string(data), "\n", "\r\n")} {
		parsed := New(lexer.NewWithFile(source, "source.sec"))
		parsed.EnableSyntaxRanges()
		program := parsed.ParseProgram()
		if len(parsed.Errors()) != 0 {
			t.Fatal(parsed.Errors())
		}
		snapshot := parsed.SyntaxSnapshot(program)
		if len(snapshot.Ranges) < 15 {
			t.Fatal("missing grammar nodes", len(snapshot.Ranges))
		}
		if snapshot.Ranges[0].Start != 0 || snapshot.Ranges[0].End != len(source) {
			t.Fatal("root lost trivia/BOM/EOF", snapshot.Ranges[0])
		}
		foundGroup, foundFunction, foundMember := false, false, false
		for _, entry := range snapshot.Ranges {
			if !entry.Complete {
				t.Fatalf("valid grammar marked uncertain: %T %q", entry.Node, source[entry.Start:entry.End])
			}
			text := source[entry.Start:entry.End]
			switch node := entry.Node.(type) {
			case *ast.Identifier:
				if node.Value == "value" && text == "((value))" {
					foundGroup = true
				}
			case *ast.FunctionDeclaration:
				if node.Name.Value == "Evaluate" {
					if !strings.HasPrefix(text, "@noPanic") || !strings.HasSuffix(text, "}") || strings.Contains(text, "Neighbor") {
						t.Fatalf("bad function envelope: %q", text)
					}
					foundFunction = true
				}
				if node.Name.Value == "Read" && strings.HasPrefix(text, "fn Read") && strings.HasSuffix(text, "}") {
					foundMember = true
				}
			}
		}
		if !foundGroup || !foundFunction || !foundMember {
			t.Fatal("lost production envelope", foundGroup, foundFunction, foundMember)
		}
		snapshot.Ranges[0].End = 1
		snapshot.Tokens[0].Lexeme = "changed"
		again := parsed.SyntaxSnapshot(program)
		if again.Ranges[0].End != len(source) || again.Tokens[0].Lexeme == "changed" {
			t.Fatal("snapshot aliases parser state")
		}
		ordinary := New(lexer.NewWithFile(source, "source.sec"))
		other := ordinary.ParseProgram()
		if !reflect.DeepEqual(program, other) || ordinary.SyntaxSnapshot(other).Ranges != nil {
			t.Fatal("source recording changes ordinary AST or is not opt-in")
		}
	}
}

// Recovery preserves actual ranges and marks only productions whose parse
// was affected; a valid following declaration keeps an independent envelope.
// Rules: rules/tooling/formatter.md — §§5,25.
func TestParserSyntaxRangesRecovery(t *testing.T) {
	source, err := os.ReadFile("../../testdata/formatter/syntax_nodes/recovery_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := New(lexer.New(string(source)))
	parsed.EnableSyntaxRanges()
	program := parsed.ParseProgram()
	if len(parsed.Errors()) == 0 {
		t.Fatal("invalid fixture parsed cleanly")
	}
	broken, neighbor := false, false
	for _, entry := range parsed.SyntaxRanges(program) {
		if fn, ok := entry.Node.(*ast.FunctionDeclaration); ok {
			if fn.Name.Value == "Broken" {
				broken = !entry.Complete
			}
			if fn.Name.Value == "Neighbor" {
				neighbor = entry.Complete && string(source[entry.Start:entry.End]) == "fn Neighbor() int { return 7 }"
			}
		}
	}
	if !broken || !neighbor {
		t.Fatal("recovery merged source boundaries", broken, neighbor)
	}
}
