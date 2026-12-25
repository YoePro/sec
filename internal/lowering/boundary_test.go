package lowering_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Lowering reads finished Semantic IR. It cannot repeat name resolution, type
// inference or overload selection, because no production file below that
// boundary sees source syntax, the analyzer or the Semantic IR builder.
// Rules: rules/compiler/compiler_pipeline.md — lowering boundaries;
// rules/compiler/semantic_ir.md — lowering consumes resolved facts.
func TestLoweringNeverResolvesSource(t *testing.T) {
	files := 0
	for _, root := range []string{".", "../mlir"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			files++
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			for _, spec := range file.Imports {
				name, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				switch name {
				case "sec/internal/sema", "sec/internal/ast", "sec/internal/ast/walk", "sec/internal/parser", "sec/internal/lexer":
					t.Errorf("%s imports %s", path, name)
				}
			}
			ast.Inspect(file, func(node ast.Node) bool {
				if selector, ok := node.(*ast.SelectorExpr); ok && selector.Sel.Name == "Build" {
					if owner, ok := selector.X.(*ast.Ident); ok && owner.Name == "semantic" {
						t.Errorf("%s builds Semantic IR", path)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 20 {
		t.Fatalf("only %d lowering files found", files)
	}
}
