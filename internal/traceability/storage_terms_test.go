package traceability

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// legacyStorageTerm matches storage wording that the canonical model replaced:
// a combined storage class, or a storage property presented as an origin.
var legacyStorageTerm = regexp.MustCompile(`(?i)\b(storage class|legacy storage|legacy call-arity|(inline|stack|heap|external|caller-provided|mapped|foreign|fixed-address|device|volatile|pinned) (storage )?origin)\b`)

// Messages, hovers and reports name storage by the canonical origins only.
// Rules: rules/memory/storage.md — §§ 4(4), 5(2), 5(5), 38(3).
func TestUserFacingStorageTermsAreCanonical(t *testing.T) {
	literals := 0
	for _, directory := range []string{"cmd/lsp", "cmd/compiler", "internal/sema", "internal/diagnostics", "internal/parser"} {
		paths, err := filepath.Glob(filepath.Join("..", "..", directory, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			files := token.NewFileSet()
			file, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(node ast.Node) bool {
				literal, ok := node.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				literals++
				if found := legacyStorageTerm.FindString(literal.Value); found != "" {
					t.Errorf("%s: user-facing text says %q", files.Position(literal.Pos()), found)
				}
				return true
			})
		}
	}
	if literals < 1000 {
		t.Fatalf("only %d string literals found", literals)
	}
}
