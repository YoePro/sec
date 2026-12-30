package planning

import (
	"os"
	"path/filepath"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Core comes first and is trusted by where it lies, its own tests stay out,
// and a program that is core itself is not loaded twice. A copy of core in a
// project gets no trust from its path.
// Rules: rules/library/core-library.md; rules/tooling/testing.md — §§ 4.3–4.4, 28.4.
func TestCoreIsLoadedOnceAndTrustedByPlace(t *testing.T) {
	root := writeProject(t, map[string]string{
		"sec/core/a.sec":         "module core\n\n/** Documented. */\nfn First() int { return 1 }\n",
		"sec/core/b.sec":         "module core\n\nfn Second() int { return 2 }\n",
		"sec/core/a_test.sec":    "module core\n\nfn Hidden() int { return 3 }\n",
		"project/sec/core/a.sec": "module core\n\nfn Forged() int { return 4 }\n",
		"main.sec":               "module main\n\nfn main() int { return First() }\n",
	})
	directory := filepath.Join(root, "sec", "core")
	loads := 0
	parse := func(path string) (*ast.Program, bool) {
		loads++
		text := readSource(t, path)
		return parser.New(lexer.NewWithFile(text, path)).Parse().Program, true
	}
	load := func(path string) *ast.Program {
		loads = 0
		program := parser.New(lexer.NewWithFile(readSource(t, path), path)).Parse().Program
		LoadCore(program, directory, parse)
		return program
	}
	names := func(program *ast.Program) (functions []string) {
		for _, statement := range program.Statements {
			if function, ok := statement.(*ast.FunctionDeclaration); ok {
				functions = append(functions, function.Name.Value)
			}
		}
		return functions
	}
	main := filepath.Join(root, "main.sec")
	program := load(main)
	if got := names(program); len(got) != 3 || got[0] != "First" || got[1] != "Second" || got[2] != "main" || loads != 2 {
		t.Fatalf("functions %v after %d loads", got, loads)
	}
	first := filepath.Join(directory, "a.sec")
	if program.SourceProvenance[first] != ast.SourceCore || program.SourceProvenance[main] == ast.SourceCore || len(program.Documentation) == 0 {
		t.Errorf("provenance %v, %d documentation comments", program.SourceProvenance, len(program.Documentation))
	}
	if core := load(first); loads != 0 || core.SourceProvenance[first] != ast.SourceCore {
		t.Errorf("a core source: %d loads, %v", loads, core.SourceProvenance)
	}
	forged := filepath.Join(root, "project", "sec", "core", "a.sec")
	if program := load(forged); program.SourceProvenance[forged] == ast.SourceCore {
		t.Error("a path that looks like core is trusted")
	}
	if ContainsCore(&ast.Program{Statements: []ast.Statement{(*ast.FunctionDeclaration)(nil)}}) {
		t.Error("a missing statement is core")
	}
	LoadCore(nil, directory, parse)
}

func readSource(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
