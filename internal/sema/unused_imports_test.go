package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// An import whose qualifier the declaring source file never names is the
// mandatory S3104 (owner decision 2026-12-09). A use through the alias, the
// path's final segment, the loader-rewritten module path, a type spelling, or
// a declaration excluded by target selection counts (§ 21(10)); only the
// declaring file's own uses count (modules.md § 10).
// Rules: rules/tooling/diagnostics.md — §§ 21(10), 22(5a); rules/projects/modules.md — §§ 10-12.
func TestUnusedImportIsMandatoryError(t *testing.T) {
	main := `module main
import "drivers/gpio"
import fmtx "fmt"
import "storage"
import "orders"
import "unused/first"
import alias "unused/second"
import "sibling"
fn Read(pin: gpio.Pin) int { return fmtx.Width() }
fn Save() int { return demo.Open() }
fn Typed(value: orders.Order) int { return 0 }
`
	other := `module main
import "elsewhere"
fn Other() int { return elsewhere.Value() + sibling.Value() }
`
	parse := func(source, file string) *ast.Program {
		p := parser.New(lexer.NewWithFile(source, file))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatalf("parser errors: %v", p.Errors())
		}
		return program
	}
	first, second := parse(main, "main.sec"), parse(other, "other.sec")
	for _, statement := range first.Statements {
		// The loader rewrote `storage.` to the module path `demo`.
		if imported, ok := statement.(*ast.ImportStatement); ok && imported.Path == "storage" {
			imported.ResolvedQualifier = "demo"
		}
	}
	last := len(first.Statements) - 1
	program := &ast.Program{Statements: append(append([]ast.Statement(nil), first.Statements[:last]...), second.Statements...)}
	analyzer := NewAnalyzer()
	// Target selection excluded Typed: its use of `orders` still counts.
	analyzer.excludedStatements = first.Statements[last:]
	analyzer.reportUnusedImports(program)
	var got []string
	for _, err := range analyzer.errors {
		if err.ID != diagnostics.UnusedImport || err.Severity != diagnostics.SeverityError || err.Help == "" {
			t.Fatalf("unexpected error: %+v", err)
		}
		got = append(got, err.File+":"+strings.Fields(err.Message)[1])
	}
	// `sibling` is used only by other.sec: import bindings are file-local.
	want := []string{`main.sec:"unused/first"`, `main.sec:"unused/second"`, `main.sec:"sibling"`}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("findings = %v, want %v", got, want)
	}
}
