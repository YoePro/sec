package sema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// A module-internal or source-file-private module-scope declaration nothing
// references is the mandatory S3107 (owner decision 2026-12-09). Public
// declarations are never reported (§ 22(9)); references from another
// statement, from a declaration excluded by selection, and from a source
// file of the module directory the plan did not load (a test or
// other-target file) count (§ 21(10)).
// Rules: rules/tooling/diagnostics.md — §§ 21(10), 22(5a), 22(9); rules/projects/modules.md — § 6.
func TestUnusedPrivateSymbolIsMandatoryError(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.sec")
	source := `module main
fn _helper() int { return 1 }
fn _recursive(count: int) int { if count > 0 { return _recursive(count - 1) }
    return 0
}
fn _testOnly() int { return 2 }
fn _otherTarget() int { return 3 }
fn _excluded() int { return 4 }
type _State struct { value: int }
type __Local struct { value: int }
let _LIMIT: int := 3
let _UNUSED: int := 4
fn Public() int { return 5 }
fn main() int {
    let state := _State { value: _LIMIT }
    return _helper() + state.value
}
fn Selected() int { return _excluded() }
`
	if err := os.WriteFile(main, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"main_test.sec":       "module main\ntest \"helper\" {\n    testing.ExpectEqual(2, _testOnly())\n}\n",
		"main.windows.sec":    "module main\nfn Windows() int { return _otherTarget() }\n",
		"unrelated.notes.txt": "_UNUSED __Local _recursive",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := parser.New(lexer.NewWithFile(source, main))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	analyzer := NewAnalyzer()
	// Selection excluded Selected; its call of _excluded still counts.
	last := len(program.Statements) - 1
	analyzer.excludedStatements = []ast.Statement{program.Statements[last]}
	active := &ast.Program{Statements: program.Statements[:last]}
	analyzer.reportUnusedPrivateSymbols(active)
	var got []string
	for _, err := range analyzer.errors {
		if err.ID != diagnostics.UnusedPrivateSymbol || err.Severity != diagnostics.SeverityError || err.Help == "" {
			t.Fatalf("unexpected error: %+v", err)
		}
		got = append(got, strings.Fields(err.Message)[2])
	}
	// _recursive only calls itself; a non-.sec file is no source.
	want := []string{"_recursive", "__Local", "_UNUSED"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("findings = %v, want %v", got, want)
	}
}
