package secmlir

import (
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

// A forbidding plan is written into the module for the cleanup lowering, an
// allowing one leaves nothing, and emission refuses both a plan that differs
// from the Semantic IR and a run-time availability test.
//
// Rules:
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 18
//   - rules/memory/destruction.md — § 11.2(3)–(5)
func TestOwnershipPolicyEmission(t *testing.T) {
	const source = `module main
type Buf struct { id: int }
impl Buf { free { } }
fn Run(c: bool) void {
    let a := Buf { id: 1 }
    if c { discard a }
    if a is available { discard a }
}
fn main() int { return 0 }
`
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	build := func(text string) *semantic.Module {
		t.Helper()
		program := parser.New(lexer.NewWithFile(text, "m.sec")).Parse().Program
		a := sema.NewAnalyzerWithScalarPlan(plan)
		if errs := a.Analyze(program); len(errs) != 0 {
			t.Fatal(errs)
		}
		module, err := semantic.Build(program, a, semantic.BuildOptions{RequestedModule: "main", SourceFiles: []string{"m.sec"}, MaxPackage: 19})
		if err != nil {
			t.Fatal(err)
		}
		return module
	}
	const attribute = `sec.ownership_bookkeeping = "forbidden"`
	dynamic := build(source)
	if out, err := EmitWithOptions(dynamic, plan, EmitOptions{DialectVersion: 14}); err != nil || strings.Contains(string(out), attribute) {
		t.Fatalf("allowed plan: %v", err)
	}
	allowed := plan
	plan.Ownership = layout.OwnershipBookkeepingFacts{Policy: layout.OwnershipBookkeepingForbidden, Provenance: "build"}
	if _, err := EmitWithOptions(dynamic, plan, EmitOptions{DialectVersion: 14}); err == nil || !strings.Contains(err.Error(), "do not match the selected plan") {
		t.Fatalf("policy mismatch: %v", err)
	}
	dynamic.Ownership = plan.Ownership
	if _, err := EmitWithOptions(dynamic, plan, EmitOptions{DialectVersion: 14}); err == nil || !strings.Contains(err.Error(), "needs ownership state at run time, which build forbids") {
		t.Fatalf("availability test: %v", err)
	}
	static := build("module main\nfn main() int { return 0 }\n")
	out, err := EmitWithOptions(static, plan, EmitOptions{DialectVersion: 14})
	if err != nil || strings.Count(string(out), attribute) != 1 {
		t.Fatalf("forbidden plan: %v\n%s", err, out)
	}
	if _, err := EmitWithOptions(static, allowed, EmitOptions{DialectVersion: 14}); err == nil {
		t.Fatal("a forbidding module was emitted under an allowing plan")
	}
}
