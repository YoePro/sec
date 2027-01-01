package server

import (
	"path/filepath"
	"testing"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	platformtarget "sec/internal/platform/target"
)

// Detached cached parses and module assembly retain recovery identity on
// sibling syntax; another request's mutable source tree cannot authorize it.
// Rules: rules/compiler/parser_recovery.md §§76.2–76.4;
// rules/tooling/lsp.md §§5.3,7.
func TestRecoveryAdmissionSourceAssembly(t *testing.T) {
	directory := t.TempDir()
	activePath := filepath.Join(directory, "active.sec")
	siblingPath := filepath.Join(directory, "sibling.sec")
	overlay := SourceOverlay{
		activePath:  "module main\nfn Active() void {}\n",
		siblingPath: "module main\nfn Sibling() void {\n Call(1\n let later := 2\n}\n",
	}
	for i := 0; i < 2; i++ {
		active, ok := ParseSource(activePath, overlay)
		if !ok {
			t.Fatal("active source missing")
		}
		AssembleModuleForTarget(active, activePath, overlay, selectionFor(t, platformtarget.Target{OS: "linux", Arch: "amd64"}).FileActive)
		if len(active.RecoveredSyntax) == 0 {
			t.Fatal("sibling recovery provenance lost")
		}
		reachable := map[ast.Node]bool{}
		for _, statement := range active.Statements {
			_ = walk.Inspect(statement, func(value any) error {
				if node, ok := value.(ast.Node); ok {
					reachable[node] = true
				}
				return nil
			})
		}
		for _, node := range active.RecoveredSyntax {
			if !reachable[node] {
				t.Fatalf("cached provenance refers to another tree: %T", node)
			}
		}
		// Mutating this request's sidecar must not mutate the cached parse.
		active.RecoveredSyntax[0] = nil
	}
}
