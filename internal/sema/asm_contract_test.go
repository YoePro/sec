package sema

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

func analyzeAsmFor(t *testing.T, name, source string, cpu target.CPUSelection) (*Analyzer, *ast.Program, []Error) {
	t.Helper()
	identity, ok := target.Parse(name)
	if !ok {
		t.Fatal(name)
	}
	definition, err := target.ResolveIdentity(identity)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	if plan.CPU, err = definition.ResolveCPU(cpu); err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(source, "asm.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzerWithScalarPlan(plan)
	return a, program, a.Analyze(program)
}

// The selected plan, never the host, decides the names and the forms of asm,
// and unsafe waives none of them. Each problem has its own place.
// Rules: rules/platform/inline_assembly.md — §§ 9–10, 13–14, 18–20, 35,
// 37–41, 62–93, 123–124, 127, 138, 141–144.
func TestAsmContract(t *testing.T) {
	const amd64, arm64, m4, riscv = "linux-amd64", "linux-arm64", "baremetal-cortex-m4", "baremetal-riscv32"
	for _, test := range []struct {
		target, body, id, message string
		column                    int
	}{
		{amd64, `asm { "nop" outputs: rax clobbers: rcx, flags, memory }`, "", "", 0},
		{arm64, `asm { "svc #0" outputs: x0 clobbers: x1, flags, memory }`, "", "", 0},
		{m4, `asm { "cpsid i" clobbers: r0, memory }`, "", "", 0},
		{riscv, `asm { "csrw mstatus, a0" clobbers: a1, memory }`, "", "", 0},
		{arm64, `asm { "nop" outputs: rax }`, diagnostics.AsmInvalidRegister, "asm output rax is not a register of linux/arm64", 28},
		{amd64, `asm { "nop" clobbers: x0 }`, diagnostics.AsmInvalidRegister, "asm clobber x0 is not a register of linux/amd64", 29},
		{riscv, `asm { "nop" clobbers: flags }`, diagnostics.AsmInvalidRegister, "asm clobber flags is not a register", 29},
		{amd64, `asm { "nop" outputs: rax, eax }`, diagnostics.AsmInvalidRegister, "asm output eax is the same register as rax", 33},
		{amd64, `asm { "nop" clobbers: rcx, rcx }`, diagnostics.AsmInvalidRegister, "listed twice", 34},
		{amd64, `asm { "nop" clobbers: rsp }`, diagnostics.AsmInvalidRegister, "the stack pointer", 29},
		{amd64, `asm { "nop" outputs: flags }`, diagnostics.AsmInvalidRegister, "cannot carry a value", 28},
		{amd64, `asm { "nop" clobbers: ymm1 }`, diagnostics.AsmInvalidRegister, "needs the CPU feature avx", 29},
		{amd64, `asm "nop\n\t.globl x"`, diagnostics.AsmForbiddenDirective, "directive .globl", 19},
		{amd64, `asm "nop; ret"`, diagnostics.AsmControlFlow, "ret would leave the function", 17},
		{amd64, `asm "pushq %rax"`, diagnostics.AsmStackEffect, "pushq changes the stack pointer", 12},
		{amd64, `asm "call malloc"`, diagnostics.AsmUndeclaredSymbol, "call names malloc", 17},
		{amd64, `asm "\u{63}li"`, diagnostics.AsmUnavailableInstruction, "cli needs machine privilege", 12},
		{amd64, `asm "\u{9}popcntq %rax, %rax"`, diagnostics.AsmUnavailableInstruction, "CPU feature popcnt", 17},
		{"unknown-wasm32", `asm "nop"`, diagnostics.AsmUnavailableInstruction, "target unknown/wasm32 has no inline assembly", 7},
	} {
		t.Run(test.target+" "+test.body, func(t *testing.T) {
			_, _, errs := analyzeAsmFor(t, test.target, "module main\nfn F() void {\n  unsafe {\n      "+test.body+"\n  }\n}\n", target.CPUSelection{})
			if test.id == "" {
				if len(errs) != 0 {
					t.Fatal(errs)
				}
				return
			}
			if len(errs) != 1 || errs[0].ID != test.id || !strings.Contains(errs[0].Message, test.message) || errs[0].Help == "" || errs[0].Line != 4 || errs[0].Column != test.column {
				t.Fatalf("want %s %q at column %d, got %+v", test.id, test.message, test.column, errs)
			}
			if test.id == diagnostics.AsmUnavailableInstruction && errs[0].Arguments[diagnostics.PlatformCauseArgument] == "" {
				t.Fatalf("no cause: %+v", errs[0])
			}
		})
	}
	if _, _, errs := analyzeAsmFor(t, amd64, "module main\nfn F() void { unsafe { asm \"popcntq %rax, %rax\" } }\n", target.CPUSelection{CPU: "x86-64-v2"}); len(errs) != 0 {
		t.Fatal(errs)
	}
}

// One register may give a value to asm and take another one from it.
// Rules: rules/platform/inline_assembly.md — §§ 30, 35–39, 137.
func TestAsmSharedRegister(t *testing.T) {
	const source = "module main\nfn F(value: int64) int64 {\n  unsafe {\n    asm { \"incq %%rax\" inputs: rax(value), rcx(value) outputs: rax(result: int64) clobbers: rcx, rax }\n    return result - value\n  }\n}\n"
	if _, _, errs := analyzeAsmFor(t, "linux-amd64", strings.ReplaceAll(source, "%%", "%"), target.CPUSelection{}); len(errs) != 0 {
		t.Fatal(errs)
	}
	_, _, errs := analyzeAsmFor(t, "linux-amd64", "module main\nfn F() int64 {\n  unsafe {\n    let early := result\n    asm { \"nop\" outputs: rax(result: int64) }\n    return result + early\n  }\n}\n", target.CPUSelection{})
	if len(errs) == 0 {
		t.Fatal("an output is visible before its asm")
	}
}

// Instruction names create no atomic, interrupt, ordering or blocking facts:
// every asm has the same effects unless it can call unknown code.
// Rules: rules/platform/inline_assembly.md — §§ 16, 48, 54–62, 81, 90, 102–105, 147–148;
// rules/analysis/effect_analysis.md — § 67.
func TestAsmEffects(t *testing.T) {
	for _, template := range []string{"nop", "lock xaddq %rax, (%rdi)", "mfence", "syscall", "pause", "call *%rax", ".byte 0x90"} {
		opaque := strings.HasPrefix(template, "call") || strings.HasPrefix(template, ".")
		for _, guarantee := range []string{"noBlock", "noPanic", "noAlloc"} {
			source := fmt.Sprintf("module main\n@%s\nfn F() void {\n  G()\n}\nfn G() void {\n  unsafe { asm %q }\n}\n", guarantee, template)
			_, _, errs := analyzeAsmFor(t, "linux-amd64", source, target.CPUSelection{})
			proven := guarantee != "noBlock" && !opaque
			if (len(errs) == 0) != proven {
				t.Errorf("@%s %q: %v", guarantee, template, errs)
			}
		}
		a, program, errs := analyzeAsmFor(t, "linux-amd64", fmt.Sprintf("module main\nfn F() void {\n  unsafe { asm { %q clobbers: memory } }\n}\n", template), target.CPUSelection{})
		if len(errs) != 0 {
			t.Fatal(errs)
		}
		body := program.Statements[slices.IndexFunc(program.Statements, func(s ast.Statement) bool { _, ok := s.(*ast.FunctionDeclaration); return ok })].(*ast.FunctionDeclaration).Body
		resolved, ok := a.ResolvedInlineAsmOf(body.Statements[0].(*ast.UnsafeStatement).Body.Statements[0].(*ast.AsmStatement))
		if !ok || resolved.Target != "linux/amd64" || resolved.Dialect != "AT&T x86-64" || !resolved.UnknownMemory || (resolved.Text.Calls || resolved.Text.RawEncoding) != opaque {
			t.Errorf("%q: %+v %v", template, resolved, ok)
		}
	}
}

// A memory clobber, or code that asm can call, ends what was proven about
// memory. Values that no address reaches keep their proofs.
// Rules: rules/platform/inline_assembly.md — §§ 47, 50, 105, 113, 140.
func TestAsmEndsMemoryProofs(t *testing.T) {
	const source = `module main
type Box struct { Value: int }
@noPanic
fn Check(box: ref mut Box) void {
  if box.Value > 0 {
    %s
    assert box.Value > 0
  }
}
`
	run := func(body string) int {
		_, _, errs := analyzeAsmFor(t, "linux-amd64", fmt.Sprintf(source, body), target.CPUSelection{})
		return len(errs)
	}
	if run("") != 0 || run(`unsafe { asm "nop" }`) != 0 {
		t.Fatal("the proof does not hold without a memory effect")
	}
	for _, block := range []string{`"nop" clobbers: memory`, `"call *%rax"`, `".byte 0x90"`} {
		if run("unsafe { asm { "+block+" } }") == 0 {
			t.Errorf("a proof about memory survives asm { %s }", block)
		}
	}
}
