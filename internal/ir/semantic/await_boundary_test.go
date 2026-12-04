package semantic

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Await is identified by its canonical source node, before operand evaluation
// or result materialization can erase its lifecycle/cancellation obligations.
// Rules: rules/concurrency/await.md §60; rules/compiler/semantic_ir.md §77(6–11).
func TestAwaitExplicitIRBoundary(t *testing.T) {
	for _, payload := range []string{"int", "void", "Result[int, TaskSpawnError]"} {
		t.Run(payload, func(t *testing.T) {
			source := fmt.Sprintf("module main\nfn Wait(value: Task[%s]) TaskOutcome[%s] {\n    return await value\n}\n", payload, payload)
			p := parser.New(lexer.NewWithFile(source, "await.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := sema.NewAnalyzer()
			if errs := a.Analyze(program); len(errs) != 0 {
				t.Fatal(errs)
			}
			var expression *ast.AwaitExpression
			ast.Visit(program, func(node any) bool {
				if await, ok := node.(*ast.AwaitExpression); ok {
					expression = await
				}
				return true
			})
			if expression == nil {
				t.Fatal("missing await")
			}
			if typ, ok := a.ResolvedTypeOf(expression); !ok || typ.Name != "TaskOutcome" || len(typ.TypeArgs) != 1 {
				t.Fatalf("lost canonical outcome: %+v, %v", typ, ok)
			}
			for _, pkg := range []uint8{3, 15, 17, 20} {
				// No emission state: the boundary must precede all materialization,
				// operand reads/moves, or cleanup registration, at every package.
				fb := &functionBuilder{owner: &builder{maxPackage: pkg}}
				value, err := fb.buildExpr(expression, 0)
				var unsupported *UnsupportedFeatureError
				if !errors.As(err, &unsupported) || unsupported.Feature != "await lifecycle, commit and cancellation" || value != (builtValue{}) {
					t.Fatalf("package %d: value=%+v error=%v", pkg, value, err)
				}
				if unsupported.Package != pkg || unsupported.Location != (Location{File: "await.sec", Line: 3, Column: 12}) || locationFromExpression(expression) != unsupported.Location {
					t.Fatalf("lost source/package provenance: %+v", unsupported)
				}
				capability := unsupported.ImplementationCapability()
				if capability.File != "await.sec" || capability.Line != 3 || capability.Column != 12 {
					t.Fatalf("lost diagnostic provenance: %+v", capability)
				}
			}
		})
	}
}

// Historical strings are neither recognized operations nor reserved callable
// names. Only the canonical schema can introduce executable await operations.
// Rules: rules/concurrency/await.md §60(3–4); rules/compiler/semantic_ir.md §77(10).
func TestAwaitLegacySpellingsHaveNoIRAuthority(t *testing.T) {
	for _, name := range []string{"TaskJoin", "TaskAwait", "TaskOutcome", "TaskTakeValue", "TaskConsume", "TaskCancelResume"} {
		t.Run(name, func(t *testing.T) {
			module, err := analyzedModule(t, "module main\nfn main() int { return 7 }\n", 20)
			if err != nil {
				t.Fatal(err)
			}
			module.Functions[0].Blocks[0].Operations[0].Kind = OpKind(name)
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), "unknown operation") {
				t.Fatalf("historical spelling gained schema authority: %v", err)
			}
		})
	}
	// TaskOutcome itself is a canonical type name, so it is intentionally
	// excluded from these ordinary user function declarations.
	for _, name := range []string{"TaskJoin", "TaskAwait", "TaskTakeValue", "TaskConsume", "TaskCancelResume"} {
		module, err := analyzedModule(t, fmt.Sprintf("module main\nfn %s() int { return 7 }\nfn main() int { return %s() }\n", name, name), 20)
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(module); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(Format(module), `call.direct "main::`+name) {
			t.Fatalf("ordinary function %s was reinterpreted: %s", name, Format(module))
		}
	}
}
