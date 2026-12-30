package target

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// hostQueries lists every compiler source that may ask which machine it runs
// on, and why. Everything else gets its target from the caller.
var hostQueries = map[string]string{
	"internal/platform/target/target.go":       "defines Host, the only conversion of the host to a target",
	"cmd/compiler/target.go":                   "the default of a command without --target",
	"cmd/lsp/target_plan.go":                   "the default of a document without a selected target",
	"cmd/lsp/analysis_configuration.go":        "the default plan of a source without a declared target",
	"cmd/lsp/allocation_profile_resolution.go": "the default plan of a source outside a project",
	"cmd/lsp/plan_selection_diagnostics.go":    "the default plan, as the command line selects it",
	"cmd/compiler/test_execution.go":           "whether this machine can run a finished test program",
	"internal/testexec/native.go":              "whether this machine can run a finished test program",
	"internal/linking/execution_state.go":      "how the host spells executable names and process environments",
	"internal/configedit/root.go":              "whether the host file system supports safe replacement",
}

// The host is asked only where a target is selected or a host tool is run. No
// later stage can fall back to it, so a cross-compiled program cannot get
// facts of the machine that compiled it.
// Rules: rules/platform/platform_model.md — § 26 "Cross compilation and host
// separation"; rules/compiler/linking.md — § 66.
func TestHostIsQueriedOnlyAtSelection(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	asked := map[string]bool{}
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
			if strings.HasPrefix(name, "internal/testsupport/") {
				return nil
			}
			files := token.NewFileSet()
			file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(node ast.Node) bool {
				selector, ok := node.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				owner, ok := selector.X.(*ast.Ident)
				if !ok {
					return true
				}
				switch query := owner.Name + "." + selector.Sel.Name; query {
				case "runtime.GOOS", "runtime.GOARCH", "platformtarget.Host", "target.Host":
					asked[name] = true
					if hostQueries[name] == "" {
						t.Errorf("%s asks for the host with %s; take the target from the caller", files.Position(node.Pos()), query)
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
	for name := range hostQueries {
		if !asked[name] {
			t.Errorf("%s no longer asks for the host; remove it from the list", name)
		}
	}
}
