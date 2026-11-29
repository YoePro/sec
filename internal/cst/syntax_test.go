package cst

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Source bytes, grammar envelopes and lexical groups remain independent layers.
// No semantic fields are copied into the concrete hierarchy.
// Rules: rules/tooling/formatter.md — §5(2–6).
func TestGrammarSyntaxNodes(t *testing.T) {
	data, err := os.ReadFile("../../testdata/formatter/syntax_nodes/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{string(data), "\xef\xbb\xbf" + strings.ReplaceAll(string(data), "\n", "\r\n")} {
		parsed := parser.New(lexer.NewWithFile(source, "source.sec"))
		parsed.EnableSyntaxRanges()
		program := parsed.ParseProgram()
		if len(parsed.Errors()) != 0 {
			t.Fatal(parsed.Errors())
		}
		snapshot := parsed.SyntaxSnapshot(program)
		document := Build(source, "source.sec")
		original := append([]Element(nil), document.Elements...)
		if !document.ApplySyntax(snapshot) || document.Text() != source || !reflect.DeepEqual(original, document.Elements) {
			t.Fatal("syntax projection changes real source")
		}
		if len(document.Syntax) < 15 || document.Syntax[0].Kind != "Program" || document.Syntax[0].Span != (Span{0, len(source)}) {
			t.Fatal("missing source root")
		}
		groups := map[int]int{}
		for index, node := range document.Syntax {
			if !node.Complete {
				t.Fatal("valid source became uncertain", node)
			}
			if node.Parent >= 0 {
				parent := document.Syntax[node.Parent]
				if node.Parent >= index || parent.Span.Start > node.Span.Start || parent.Span.End < node.Span.End {
					t.Fatal("invalid parent", parent, node)
				}
			}
			if node.First < 0 || node.Last < node.First || document.Elements[node.First].Span.Start < node.Span.Start || document.Elements[node.Last].Span.End > node.Span.End {
				t.Fatal("invalid element envelope", node)
			}
			for _, group := range node.Groups {
				groups[group]++
				if node.Span.Start > document.Groups[group].Span.Start || node.Span.End < document.Groups[group].Span.End {
					t.Fatal("group escaped syntax owner")
				}
			}
		}
		for i := range document.Groups {
			if groups[i] != 1 {
				t.Fatal("delimiter group ownership", i, groups[i])
			}
		}
		before := append([]SyntaxNode(nil), document.Syntax...)
		if !document.ApplySyntax(snapshot) || !reflect.DeepEqual(before, document.Syntax) {
			t.Fatal("reapplication is not stable")
		}
		otherParser := parser.New(lexer.NewWithFile(source, "source.sec"))
		otherParser.EnableSyntaxRanges()
		otherProgram := otherParser.ParseProgram()
		otherDocument := Build(source, "source.sec")
		if !otherDocument.ApplySyntax(otherParser.SyntaxSnapshot(otherProgram)) || !reflect.DeepEqual(document.Syntax, otherDocument.Syntax) {
			t.Fatal("reparse changed concrete grammar identities/ranges")
		}
		for _, stmt := range program.Statements {
			span, ok := document.SyntaxSpan(stmt)
			if !ok || span.End <= span.Start {
				t.Fatalf("no exact top-level envelope for %T", stmt)
			}
			if fn, ok := stmt.(*ast.FunctionDeclaration); ok && fn.Name.Value == "Evaluate" && !strings.HasPrefix(source[span.Start:span.End], "@noPanic") {
				t.Fatal("attribute detached")
			}
		}
		wrong := snapshot
		wrong.Tokens = append([]lexer.Token(nil), snapshot.Tokens...)
		wrong.Tokens[0].Lexeme = "foreign"
		if document.ApplySyntax(wrong) || len(document.Syntax) != 0 {
			t.Fatal("accepted stale/foreign token tape")
		}
	}
}

// The parser marks a recovered production uncertain without merging the next
// valid declaration, while exact lossless bytes remain available to tooling.
// Rules: rules/tooling/formatter.md — §§5,25.
func TestGrammarSyntaxRecovery(t *testing.T) {
	source, err := os.ReadFile("../../testdata/formatter/syntax_nodes/recovery_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.New(string(source)))
	parsed.EnableSyntaxRanges()
	program := parsed.ParseProgram()
	if len(parsed.Errors()) == 0 {
		t.Fatal("invalid fixture accepted")
	}
	doc := Build(string(source), "")
	if !doc.ApplySyntax(parsed.SyntaxSnapshot(program)) || doc.Text() != string(source) {
		t.Fatal("lost recovered source")
	}
	found := false
	for _, stmt := range program.Statements {
		if fn, ok := stmt.(*ast.FunctionDeclaration); ok {
			_, complete := doc.SyntaxSpan(fn)
			if fn.Name.Value == "Broken" && complete {
				t.Fatal("recovered body admitted as complete")
			}
			if fn.Name.Value == "Neighbor" {
				found = complete
			}
		}
	}
	if !found {
		t.Fatal("valid neighbor lost its independent source range")
	}
	if regions := doc.FormattingRegions(program); regions != nil {
		t.Fatal("uncertain grammar range fell back to a guessed formatting region", regions)
	}
}
