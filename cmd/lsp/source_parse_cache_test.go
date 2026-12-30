package main

import (
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/compiler/planning"
	"sec/internal/lexer"
	lspserver "sec/internal/lsp/server"
	"sec/internal/parser"
	"sec/internal/sema"
	"sec/internal/sourceimports"
)

// Import qualification and trusted provenance are consumer mutations. Neither
// the cold nor warm source loader result may mutate the next request's syntax.
// Rules: rules/tooling/lsp.md — §§5.3(1–4),7;
// rules/projects/modules.md — §§7–9; rules/library/core-library.md.
func TestSourceParseCacheQualificationIsolation(t *testing.T) {
	text, err := os.ReadFile("../../testdata/lsp/source_parse_cache/syntax.sec")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "syntax.sec")
	overlay := sourceOverlay{Sources: map[string]string{normalizedSourcePath(path): string(text)}}
	fresh := parser.New(lexer.NewWithFile(string(text), path)).Parse()
	if fresh.Fatal || len(fresh.Diagnostics) != 0 {
		t.Fatal(fresh.Diagnostics)
	}
	for _, module := range []string{"first.module", "second.module"} {
		program, ok := parseSourceInclude(path, overlay)
		if !ok || !reflect.DeepEqual(program, fresh.Program) {
			t.Fatal("cached import differs before qualification")
		}
		sourceimports.QualifyModule(program.Statements, module)
		if reflect.DeepEqual(program, fresh.Program) {
			t.Fatal("test did not exercise import rewriting")
		}
		planning.LoadCore(program, filepath.Dir(path), nil)
		if program.SourceProvenance[path] != ast.SourceCore {
			t.Fatal("test did not exercise provenance mutation")
		}
		program.Documentation = nil
		program.Comments = nil
	}
	program, ok := lspserver.ParseSource(path, overlay.Sources)
	if !ok || !reflect.DeepEqual(program, fresh.Program) {
		t.Fatal("source cache retained qualification or provenance from another request")
	}
}

// New document versions deliberately run fresh Sema. Reusing raw core/import
// parses must not retain analyzed AST changes or double-qualify declarations.
// Each syntax source is also independently compared with the canonical parser.
// Rules: rules/tooling/lsp.md — §§5.3(1–4),7;
// rules/compiler/parser_recovery.md — "Recovery goals".
func TestSourceParseCacheAcrossDocumentAnalyses(t *testing.T) {
	uri, text := targetAnalysisFixture(t)
	overlay := sourceOverlay{}
	analyzeVersion := func(text string) []byte {
		t.Helper()
		result := analyzeLSPDocumentResult(uri, parseProgramForLSP(uri, text), overlay, sema.AnalysisInteractive)
		data, err := json.Marshal([]any{result.program, result.importErrors, result.semanticErrors, result.analyzer.InterfaceConformances()})
		if err != nil {
			t.Fatal(err)
		}
		for path := range result.program.SourceProvenance {
			source, err := lspserver.ReadSource(path, overlay.Sources)
			if err != nil {
				t.Fatal(err)
			}
			fresh := parser.New(lexer.NewWithFile(string(source), path)).Parse()
			cached, ok := lspserver.ParseSource(path, overlay.Sources)
			// big.Int.Set detaches the limbs and may normalize an allocated
			// empty limb slice to nil. Normalize only fresh literal storage;
			// this does not change any integer value or source syntax.
			ast.Visit(fresh.Program, func(node any) bool {
				if literal, ok := node.(*ast.IntegerLiteral); ok && literal.BigValue != nil {
					literal.BigValue = new(big.Int).Set(literal.BigValue)
				}
				return true
			})
			if !ok || fresh.Fatal || !reflect.DeepEqual(cached, fresh.Program) {
				t.Fatalf("analyzed source contaminated cached parse: %s", filepath.Base(path))
			}
		}
		return data
	}
	first := analyzeVersion(text)
	analyzeVersion(text + "\n// another document version\n")
	if next := analyzeVersion(text); string(next) != string(first) {
		t.Fatal("reused source syntax changed semantic results across document versions")
	}
}
