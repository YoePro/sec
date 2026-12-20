package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

const ownedArenaSource = `module main

fn run() Result[int, AllocationError] {
    let mut fixed := try Arena.WithCapacity(4096)
    let mut growing := try Arena.Growable(64)
    if fixed.HasResetHeadroom {
        fixed.Reset()
    }
    growing.Reset()
    growing.Release()
    return Ok(0)
}

fn main() int {
    match run() {
        Ok(code) => {
            return code
        }
        Err(_) => {
            return 2
        }
    }
}
`

// Arena.WithCapacity and Arena.Growable build the checked owned creation
// over the selected allocation context and the provider of the active
// context (the interim hosted mapping until the MD-151 catalogs exist), the
// Arena value reclaiming its chunks; Reset, HasResetHeadroom and Release of
// such an owner follow the same chain as FromBuffer. Sec MLIR verifies on
// 64- and 32-bit targets.
// Rules: rules/memory/arena.md — §§ 12(1)–(10), 13(1)–(7), 35, 43;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 111–112, 115–116;
// rules/platform/target_profiles.md — § 41A(10).
func TestOwnedArenaCreationEmission(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	for _, arch := range []string{"amd64", "armv7"} {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.NewWithFile(ownedArenaSource, "owned-arena.sec"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := sema.NewAnalyzerWithScalarPlan(plan)
		a.SetAllocationProfile("hosted")
		if errors := a.Analyze(program); len(errors) != 0 {
			t.Fatal(errors)
		}
		m, err := semantic.Build(program, a, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 19})
		if err != nil {
			t.Fatal(err)
		}
		if err := semantic.Verify(m); err != nil {
			t.Fatal(err)
		}
		ir := semantic.Format(m)
		for _, want := range []string{"arena.create-owned-fixed", "arena.create-growable", "authority=OwningValue", `capacity="owned-fixed-bytes"`, `capacity="owned-growable-chunks"`, "arena.has-reset-headroom", "arena.reset", "arena.release", "hidden-allocation-context"} {
			if !strings.Contains(ir, want) {
				t.Fatalf("%s: Semantic IR misses %q:\n%s", arch, want, ir)
			}
		}
		wire, err := EmitWithOptions(m, plan, EmitOptions{DialectVersion: 15})
		if err != nil {
			t.Fatal(err)
		}
		text := string(wire)
		for _, want := range []string{`"sec.arena.create_owned_fixed"`, `"sec.arena.create_growable"`, `"sec.arena.release"`} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s: Sec MLIR misses %s:\n%s", arch, want, text)
			}
		}
		verify := exec.Command(tool, "--sec-verify-allocation-contexts", "--sec-verify-arenas", "-", "-o", os.DevNull)
		verify.Stdin = bytes.NewReader(wire)
		if result, err := verify.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s\n%s", arch, err, result, text)
		}
	}
}

// Without an enabled compiler-managed allocation capability the owned
// creation keeps its unresolved provider contract and stops at the
// allocation-lowering boundary instead of inventing a provider.
// Rules: rules/memory/arena.md — § 12(7); rules/platform/target_profiles.md — § 41A(7).
func TestOwnedArenaCreationNeedsProvider(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(ownedArenaSource, "owned-arena.sec"))
	program := p.ParseProgram()
	a := sema.NewAnalyzerWithScalarPlan(plan)
	a.SetAllocationProfile("noalloc")
	errors := a.Analyze(program)
	if len(errors) == 0 {
		if _, err := semantic.Build(program, a, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 19}); err == nil {
			t.Fatal("owned Arena creation built without a resolved provider")
		}
	}
	plans := ownedCreationPlans(a, program)
	if len(errors) == 0 && len(plans) == 0 {
		t.Fatal("noalloc owned creation was neither rejected nor planned")
	}
	for call, plan := range plans {
		if plan.ProviderPlan != "" || len(plan.Unresolved) == 0 {
			t.Fatalf("%v: noalloc owned creation has provider %q, unresolved %v", call, plan.ProviderPlan, plan.Unresolved)
		}
	}
}

// ownedCreationPlans collects the resolved plans of the WithCapacity and
// Growable calls of a program.
// Rules: rules/memory/arena.md — §§ 12, 13.
func ownedCreationPlans(a *sema.Analyzer, program *ast.Program) map[*ast.CallExpression]sema.ResolvedArenaOperationPlan {
	plans := map[*ast.CallExpression]sema.ResolvedArenaOperationPlan{}
	seen := map[uintptr]bool{}
	var walk func(reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Ptr:
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			if call, ok := v.Interface().(*ast.CallExpression); ok {
				if plan, found := a.ResolvedArenaOperationPlanOf(call); found && plan.Operation == sema.ArenaOperationCreate && plan.BackingKind == "owned" {
					plans[call] = plan
				}
			}
			walk(v.Elem())
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		case reflect.Slice:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		}
	}
	walk(reflect.ValueOf(program))
	return plans
}
