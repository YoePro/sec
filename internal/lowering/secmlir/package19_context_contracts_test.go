package secmlir

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	platformtarget "sec/internal/platform/target"
	"sec/internal/testsupport"
)

// package19LocalContextContract builds a logical compiler-local context proof
// over a stack-backed Arena and exercises synchronous forwarding. The original
// returned reference comes from the caller; all Arena references stay internal.
// This is verifier input, not a source context-selection producer.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§54–55,128,159;
// rules/mlir/packages/sec-mlir-dialect_package15.md — §§93–96.
func package19LocalContextContract(t *testing.T, arch string) (*semantic.Module, *semantic.Function) {
	t.Helper()
	source, err := os.ReadFile("../../../testdata/lowering/package19_context_contracts.sec")
	if err != nil {
		t.Fatal(err)
	}
	m, err := buildPackage19TargetSource(t, string(source), "linux", arch)
	if err != nil {
		t.Fatal(err)
	}
	withoutCallABIs(m)
	fn := m.Functions[0]
	fn.ReturnType = fn.Parameters[0].Value.Type
	fn.ReturnOrigins = []semantic.ReturnOrigin{{Kind: semantic.ReturnOriginParameter, Parameter: 0}}
	for _, block := range fn.Blocks {
		for i, op := range block.Operations {
			if op.Kind == semantic.OpReturn {
				block.Operations[i].Operands = []semantic.ValueID{fn.Parameters[0].Value.ID}
			}
		}
	}
	contextType := m.Types.InternAllocationContext()
	void := m.Types.Intern(semantic.Type{Kind: semantic.TypeVoid})
	context := semantic.Value{ID: 60000, Type: contextType, Ownership: semantic.OwnershipCompilerTemporary}
	facts := &semantic.AllocationContextFacts{Value: context.ID, Origin: semantic.ContextCompilerLocal, OriginPlan: "bounded-stack-frame-and-no-escape"}
	producer := semantic.Operation{Kind: semantic.OpAllocationContextCompilerLocal, Results: []semantic.Value{context}, AllocationContext: facts}
	callee := &semantic.Function{ID: "main::$ContextConsumer", Name: "$ContextConsumer", ReturnType: void, RequiresAllocationContext: true,
		Parameters: []semantic.Parameter{{Name: "$context", HiddenAllocationContext: true, Value: semantic.Value{ID: 0, Type: contextType, Ownership: semantic.OwnershipCompilerTemporary}}},
		Blocks:     []*semantic.Block{{ID: 0, Operations: []semantic.Operation{{Kind: semantic.OpReturn}}}}}
	selection := *facts
	call := semantic.Operation{Kind: semantic.OpDirectCall, Callee: callee.ID, Operands: []semantic.ValueID{context.ID}, ArgumentActions: []semantic.ArgumentAction{semantic.ArgumentAllocationContext}, AllocationContext: &selection}
	fn.Blocks[0].Operations = append([]semantic.Operation{producer, call}, fn.Blocks[0].Operations...)
	m.Functions = append(m.Functions, callee)
	if err := semantic.Verify(m); err != nil {
		t.Fatal(err)
	}
	return m, fn
}

// package19LocalContextReborrow creates a valid reborrow from local Arena
// backing, either ending it internally or returning it under an incompatible
// caller-origin declaration. The stale no-escape proof cannot certify an escape.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§55,159;
// rules/compiler/semantic_ir.md — §96(5).
func package19LocalContextReborrow(t *testing.T, fn *semantic.Function, escape bool) {
	t.Helper()
	values := map[semantic.ValueID]semantic.TypeID{}
	for _, p := range fn.Parameters {
		values[p.Value.ID] = p.Value.Type
	}
	for _, b := range fn.Blocks {
		for _, op := range b.Operations {
			for _, v := range op.Results {
				values[v.ID] = v.Type
			}
		}
	}
	for _, b := range fn.Blocks {
		for i, op := range b.Operations {
			if op.Kind == semantic.OpReferenceDerefPlace && len(op.Operands) == 1 && op.Operands[0] != fn.Parameters[0].Value.ID && values[op.Operands[0]] == fn.ReturnType {
				facts := *op.Reference
				facts.SourceBorrow = facts.Borrow
				facts.Borrow, facts.Lifetime = 60001, 60001
				reborrow := semantic.Operation{Kind: semantic.OpReferenceReborrowMutable, Operands: []semantic.ValueID{op.Results[0].ID}, Results: []semantic.Value{{ID: 60001, Type: fn.ReturnType, Ownership: semantic.OwnershipMutableReference}}, Reference: &facts, ReferenceGuard: op.ReferenceGuard, Location: op.Location}
				tail := []semantic.Operation{{Kind: semantic.OpReturn, Operands: []semantic.ValueID{60001}, Location: op.Location}}
				if !escape {
					tail = append([]semantic.Operation{{Kind: semantic.OpReferenceEndBorrow, Operands: []semantic.ValueID{60001}, Reference: &facts, Location: op.Location}}, b.Operations[i+1:]...)
				}
				b.Operations = append(append(b.Operations[:i+1:i+1], reborrow), tail...)
				return
			}
		}
	}
	t.Fatal("fixture has no successful local Arena dereference")
}

// withoutCallABIs drops the call ABI table of a module whose signatures a test
// rewrites; the table describes the signatures the builder produced.
// Rules: rules/mlir/packages/sec-mlir-dialect_package25.md — § 38.
func withoutCallABIs(module *semantic.Module) {
	module.CallABIs = nil
	for _, fn := range module.Functions {
		fn.CallABI = 0
		for bi := range fn.Blocks {
			for oi := range fn.Blocks[bi].Operations {
				fn.Blocks[bi].Operations[oi].CallABI = 0
			}
		}
	}
}

// package19UncheckedDialect deliberately bypasses only the Go admission gate in
// tests, so an invalid semantic contract must also be rejected independently by
// the native verifier. No unverified module is published by a production API.
// Rules: rules/compiler/semantic_ir.md — §§106–107; P19 §159.
func package19UncheckedDialect(t *testing.T, module *semantic.Module, width uint16) []byte {
	t.Helper()
	symbols, err := resolvedFunctionSymbols(module, false)
	if err != nil {
		t.Fatal(err)
	}
	e := &emitter{schemaVersion: 15, module: module, types: map[semantic.TypeID]string{}, visiting: map[semantic.TypeID]bool{}, functions: symbols, plan: testPlan(width)}
	if err := e.emitModule(); err != nil {
		t.Fatal(err)
	}
	return []byte(e.out.String())
}

// TestPackage19LocalContextNoEscapeContract covers the entire remaining local
// context escape row using public IR/transport gates and actual native P15/P19
// verification. Both widths have a positive returned caller reference control.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§55,128,159.
func TestPackage19LocalContextNoEscapeContract(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	for _, target := range []struct {
		arch  string
		width uint16
	}{{"armv7", 32}, {"amd64", 64}} {
		t.Run(target.arch, func(t *testing.T) {
			m, fn := package19LocalContextContract(t, target.arch)
			package19LocalContextReborrow(t, fn, false)
			if err := semantic.Verify(m); err != nil {
				t.Fatal(err)
			}
			wire, err := semantic.Serialize(m)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := semantic.Deserialize(wire)
			if err != nil {
				t.Fatal(err)
			}
			run := func(output []byte, want string) {
				t.Helper()
				cmd := exec.Command(tool, "--sec-verify-allocation-contexts", "--sec-verify-reference-guards", "--sec-verify-borrow-semantics", "--sec-verify-arenas", "-", "-o", os.DevNull)
				cmd.Stdin = bytes.NewReader(output)
				result, err := cmd.CombinedOutput()
				if want == "" {
					if err != nil {
						t.Fatalf("%v: %s", err, result)
					}
					return
				}
				if err == nil || !strings.Contains(string(result), want) {
					t.Fatalf("want %q: %v: %s", want, err, result)
				}
			}
			definition, _ := platformtarget.Find(platformtarget.Target{OS: "linux", Arch: target.arch})
			plan, _ := definition.ScalarPlan()
			positive, err := EmitWithOptions(restored, plan, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			run(positive, "")
			package19LocalContextReborrow(t, fn, true)
			if err := semantic.Verify(m); err == nil || !strings.Contains(err.Error(), "does not derive from a reference parameter") {
				t.Fatalf("escaped local reference: %v", err)
			}
			if wire, err := semantic.Serialize(m); err == nil || len(wire) != 0 {
				t.Fatal("serialized invalid local escape")
			}
			if output, err := EmitWithOptions(m, testPlan(target.width), EmitOptions{DialectVersion: 15}); err == nil || len(output) != 0 {
				t.Fatal("emitted invalid local escape")
			}
			run(package19UncheckedDialect(t, m, target.width), "returned reference has an unknown origin")
		})
	}
}

// package19ContextSelectionContract constructs explicit/proven capability
// selection over a represented Arena Place. The fixture never synthesizes an
// ambient context from the lexical Place; target/local producers take no Arena.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§53–55,118–120,159.
func package19ContextSelectionContract(t *testing.T, width uint16, origin string) (*semantic.Module, *semantic.Operation) {
	t.Helper()
	m, _ := arenaOperationFixture(semantic.OpArenaNew, width)
	fn := m.Functions[0]
	contextType := m.Types.InternAllocationContext()
	facts := &semantic.AllocationContextFacts{Value: 60000, Origin: origin, OriginPlan: "resolved-selection-proof"}
	producer := semantic.Operation{Kind: semantic.OpAllocationContextTarget, Results: []semantic.Value{{ID: 60000, Type: contextType, Ownership: semantic.OwnershipCompilerTemporary}}, AllocationContext: facts}
	switch origin {
	case semantic.ContextCompilerLocal:
		producer.Kind = semantic.OpAllocationContextCompilerLocal
	case semantic.ContextExplicitArena:
		producer.Kind = semantic.OpAllocationContextFromArena
		producer.Operands = []semantic.ValueID{4}
		facts.Domain = 5
	}
	void := m.Types.Intern(semantic.Type{Kind: semantic.TypeVoid})
	callee := &semantic.Function{ID: "main::$ContextConsumer", Name: "$ContextConsumer", ReturnType: void, RequiresAllocationContext: true,
		Parameters: []semantic.Parameter{{Name: "$context", HiddenAllocationContext: true, Value: semantic.Value{ID: 0, Type: contextType, Ownership: semantic.OwnershipCompilerTemporary}}},
		Blocks:     []*semantic.Block{{ID: 0, Operations: []semantic.Operation{{Kind: semantic.OpReturn}}}}}
	selection := *facts
	call := semantic.Operation{Kind: semantic.OpDirectCall, Callee: callee.ID, Operands: []semantic.ValueID{facts.Value}, ArgumentActions: []semantic.ArgumentAction{semantic.ArgumentAllocationContext}, AllocationContext: &selection}
	ops := fn.Blocks[0].Operations
	fn.Blocks[0].Operations = append(append(append([]semantic.Operation{}, ops[:1]...), producer, call), ops[1:]...)
	m.Functions = append(m.Functions, callee)
	if err := semantic.Verify(m); err != nil {
		t.Fatal(err)
	}
	return m, &fn.Blocks[0].Operations[1]
}

// TestPackage19LexicalArenaContextContract closes the lexical-selection
// negative row: neither target nor compiler-local context can consume a lexical
// Arena, and selecting it explicitly needs its resolved proof and domain.
// Positive controls verify and roundtrip all three permitted producer forms.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§54,55,59,159.
func TestPackage19LexicalArenaContextContract(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	for _, width := range []uint16{32, 64} {
		run := func(output []byte, want string) {
			t.Helper()
			cmd := exec.Command(tool, "--sec-verify-allocation-contexts", "--sec-verify-arenas", "--sec-verify-reference-guards", "--sec-verify-borrow-semantics", "-", "-o", os.DevNull)
			cmd.Stdin = bytes.NewReader(output)
			result, err := cmd.CombinedOutput()
			if want == "" {
				if err != nil {
					t.Fatalf("%v: %s", err, result)
				}
				return
			}
			if err == nil || !strings.Contains(string(result), want) {
				t.Fatalf("want %q: %v: %s", want, err, result)
			}
		}
		for _, origin := range []string{semantic.ContextTarget, semantic.ContextCompilerLocal, semantic.ContextExplicitArena} {
			m, _ := package19ContextSelectionContract(t, width, origin)
			wire, err := semantic.Serialize(m)
			if err != nil {
				t.Fatal(err)
			}
			m, err = semantic.Deserialize(wire)
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(m, testPlan(width), EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			run(output, "")
		}
		for _, test := range []struct {
			name, origin, ir, native string
			mutate                   func(*semantic.Operation)
		}{
			{"target guesses lexical Arena", semantic.ContextTarget, "escapes through alloc-context.", "requires zero operands", func(op *semantic.Operation) { op.Operands = []semantic.ValueID{4} }},
			{"local guesses lexical Arena", semantic.ContextCompilerLocal, "escapes through alloc-context.", "requires zero operands", func(op *semantic.Operation) { op.Operands = []semantic.ValueID{4} }},
			{"explicit selection without proof", semantic.ContextExplicitArena, "resolved origin plan", "resolved origin plan", func(op *semantic.Operation) { op.AllocationContext.OriginPlan = "" }},
			{"explicit selection without domain", semantic.ContextExplicitArena, "authority/domain", "authority and its domain", func(op *semantic.Operation) { op.AllocationContext.Domain = 0 }},
		} {
			t.Run(fmt.Sprintf("%d/%s", width, test.name), func(t *testing.T) {
				m, producer := package19ContextSelectionContract(t, width, test.origin)
				test.mutate(producer)
				if err := semantic.Verify(m); err == nil || !strings.Contains(err.Error(), test.ir) {
					t.Fatalf("want %q: %v", test.ir, err)
				}
				if output, err := semantic.Serialize(m); err == nil || len(output) != 0 {
					t.Fatal("serialized implicit/unproven selection")
				}
				if output, err := EmitWithOptions(m, testPlan(width), EmitOptions{DialectVersion: 15}); err == nil || len(output) != 0 {
					t.Fatal("emitted implicit/unproven selection")
				}
				run(package19UncheckedDialect(t, m, width), test.native)
			})
		}
	}
}
