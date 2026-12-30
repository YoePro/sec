package target

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/layout"
)

// Only the resolver writes facts into a plan. Every other package passes on
// one that it was given, or none, so a partly filled plan never becomes
// compiler input. The planning package adds the manifest's two policies and
// verifies the plan again.
// Rules: rules/platform/platform_model.md — § 21.
func TestPlansAreConstructedByTheResolver(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	constructed := false
	for _, directory := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, directory), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(relative)
			files := token.NewFileSet()
			file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(node ast.Node) bool {
				literal, ok := node.(*ast.CompositeLit)
				if !ok || len(literal.Elts) == 0 {
					return true
				}
				if plan, ok := literal.Type.(*ast.SelectorExpr); ok && plan.Sel.Name == "ResolvedScalarPlan" {
					if name == "internal/platform/target/target.go" {
						constructed = true
					} else {
						t.Errorf("%s constructs a plan; resolve it with internal/compiler/planning", files.Position(node.Pos()))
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
	if !constructed {
		t.Error("the resolver no longer constructs plans here")
	}
	for _, definition := range Definitions() {
		if plan, err := definition.ScalarPlan(); err == nil && plan.Validate() != nil {
			t.Errorf("%s-%s: the resolver returned an unverified plan: %v", definition.OS, definition.Arch, plan.Validate())
		}
	}
	if err := (layout.ResolvedScalarPlan{PointerWidthBits: 64}).Validate(); err == nil {
		t.Error("a plan without a target is valid")
	}
}
