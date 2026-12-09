package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// TestSelectDefaultProducesVerifiedIR retains the explicit sole-default commit
// while ordinary CFG handles fallthrough, return, nested scopes and cleanup.
// Rules: rules/concurrency/select.md — §§33,35,38,44,55;
// rules/compiler/semantic_ir.md — §80(11–13);
// rules/memory/destruction.md — §13.
func TestSelectDefaultProducesVerifiedIR(t *testing.T) {
	for _, source := range []string{
		"fn Probe() void { select { default => {} } }",
		"fn Probe() int { select { default => { return 7 } } }",
		"fn Probe() int { select { default => { select { default => { return 7 } } } } }",
		"fn Probe() void { defer { select { default => { discard 0 } } } }",
		`fn Probe() int {
 let mut value := 0
 select { default => {
  defer { value = value + 10 }
  value = value + 1
 } }
 return value
}`,
	} {
		module := buildSelectDefaultModule(t, source)
		if err := Verify(module); err != nil {
			t.Fatalf("%v\n%s", err, Format(module))
		}
		text := Format(module)
		want := strings.Count(source, "select")
		if got := strings.Count(text, string(OpSelectDefaultCommit)); got != want {
			t.Fatalf("default commits=%d want=%d:\n%s", got, want, text)
		}
		if strings.Contains(source, "defer") && !strings.Contains(text, "cleanup.") {
			t.Fatal("default branch cleanup disappeared", text)
		}
	}
}

// TestSelectDefaultCommitRejectsHiddenEffects prevents lowering from erasing
// an operand, ownership/cancellation-like payload, or unrelated effect facts.
// Rules: rules/concurrency/select.md — §§7–9,33,35,55(3–4).
func TestSelectDefaultCommitRejectsHiddenEffects(t *testing.T) {
	for _, op := range []Operation{
		{Kind: OpSelectDefaultCommit, Operands: []ValueID{1}},
		{Kind: OpSelectDefaultCommit, Results: []Value{{ID: 1}}},
		{Kind: OpSelectDefaultCommit, Successors: []BranchTarget{{Block: 1}}},
		{Kind: OpSelectDefaultCommit, Ownership: &OwnershipFacts{}},
		{Kind: OpSelectDefaultCommit, Storage: 1},
		{Kind: OpSelectDefaultCommit, AtomicOrder: "SeqCst"},
		{Kind: OpSelectDefaultCommit, Reason: "cancelled"},
		{Kind: OpReturn},
	} {
		if err := VerifySelectDefaultCommit(op); err == nil {
			t.Fatalf("effectful commit accepted: %+v", op)
		}
	}
	if err := VerifySelectDefaultCommit(Operation{Kind: OpSelectDefaultCommit, Operands: []ValueID{}, Results: []Value{}}); err != nil {
		t.Fatal("empty operand/result lists are allowed", err)
	}
	module := buildSelectDefaultModule(t, "fn Probe() void { select { default => {} } }")
	for _, block := range module.Functions[0].Blocks {
		for i := range block.Operations {
			if block.Operations[i].Kind == OpSelectDefaultCommit {
				block.Operations[i].AtomicOrder = "SeqCst"
				if err := Verify(module); err == nil {
					t.Fatal("module verifier missed effectful default commit")
				}
				return
			}
		}
	}
	t.Fatal("missing default commit")
}

// buildSelectDefaultModule uses the ordinary source/Sema/IR pipeline and enables
// cleanup for the branch scope. It introduces no alternate select builder.
// Rules: rules/compiler/compiler_pipeline.md — §§32–34;
// rules/concurrency/select.md — §§33,38,55.
func buildSelectDefaultModule(t *testing.T, source string) *Module {
	t.Helper()
	p := parser.New(lexer.NewWithFile("module main\n"+source+"\n"+selectDurationUnits(t), "default-select.sec"))
	program := p.ParseProgram()
	if errors := p.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	a := sema.NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 17})
	if err != nil {
		t.Fatalf("%v\nsource:\n%s", err, source)
	}
	return module
}
