package sema

import (
	"math/big"
	"slices"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/platform/target"
)

// asmSections is the program that the contract cases put their asm into.
const asmSections = `module main
type Pair struct { Left: int64, Right: int64 }
let Table: int64 := 7
let mut Counter: int64 := 0
extern "C" fn getpid() c::int
fn Calculate() void {}
fn Fails() void { panic "no" }
fn Twice(value: int64) int64 { return value }
fn Twice(value: int32) int32 { return value }
fn Generic[T](value: T) T { return value }
fn F(value: int64, small: int8, ratio: float64, source: RawPtr[byte], size: int) void {
  let fixed: int64 := 1
  let mut local: int64 := 2
  let mut pair := Pair{Left: 1, Right: 2}
  discard value + fixed + local + pair.Left
  unsafe {
BODY
  }
}
`

func withoutUnused(errs []Error) []Error {
	return slices.DeleteFunc(errs, func(err Error) bool { return strings.HasPrefix(err.Message, "parameter ") })
}

func asmSectionErrors(t *testing.T, name, body string) []Error {
	t.Helper()
	_, _, errs := analyzeAsmFor(t, name, strings.Replace(asmSections, "BODY", body, 1), target.CPUSelection{})
	return withoutUnused(errs)
}

// Each section has its own rules, and a promise that is known to be wrong is
// an error at its own place.
// Rules: rules/platform/inline_assembly.md — §§ 158.1–158.7.
func TestAsmSections(t *testing.T) {
	const amd64, arm64, riscv = "linux-amd64", "linux-arm64", "linux-riscv64"
	for _, test := range []struct{ target, body, id, message string }{
		// Typed outputs.
		{amd64, "asm { \"nop\" outputs: rax(a: int64), edx(b: uint32), xmm0(c: float64), rcx }\ndiscard a\ndiscard b\ndiscard c", "", ""},
		{amd64, "asm { \"nop\" outputs: rax(a) }\ndiscard a", diagnostics.AsmOutputNeedsType, "asm output a has no type"},
		{amd64, "asm { \"nop\" outputs: rax(a: int32) }\ndiscard a", diagnostics.AsmInvalidRegisterOperandType, "64 bits but int32 is 32 bits"},
		{amd64, "asm { \"nop\" outputs: rax(a: Pair) }\ndiscard a", diagnostics.AsmInvalidRegisterOperandType, "cannot use Pair"},
		// Operand classes.
		{amd64, "asm { \"movq {src}, {dst}\\nshlq {shift}, {dst}\" inputs: reg(src: value), imm(shift: 8) outputs: reg(dst: int64) }\ndiscard dst", "", ""},
		{amd64, `asm { "movq {cell}, %rax\nmovq 8({base}), %rcx" inputs: mem(cell: local.Ptr), addr(base: pair.Ptr) clobbers: rax, rcx }`, "", ""},
		{amd64, `asm { "movb {src}, %al" inputs: reg(src: small) clobbers: rax }`, "", ""},
		{arm64, `asm { "nop" inputs: reg(src: small) }`, diagnostics.AsmInvalidRegisterOperandType, "reg is 32 or 64 bits on linux/arm64"},
		{riscv, `asm { "nop" inputs: reg(src: ratio) }`, diagnostics.AsmInvalidRegisterOperandType, "has no such register"},
		{amd64, `asm { "nop" inputs: reg(value) }`, diagnostics.AsmInvalidRegister, "asm input reg needs an alias"},
		{amd64, `asm { "nop" inputs: reg(src: size) }`, diagnostics.AsmInvalidRegisterOperandType, "target-sized int"},
		{amd64, `asm { "nop" inputs: mem(cell: value) }`, diagnostics.AsmInvalidRegisterOperandType, "needs an address, not int64"},
		{amd64, `asm { "nop" inputs: imm(n: value) }`, diagnostics.AsmInvalidContract, "known at compile time"},
		{amd64, `asm { "shlq {n}, %rax" inputs: imm(n: 300) clobbers: rax }`, diagnostics.AsmInvalidContract, "shlq takes an immediate from 0 to 255, but n is 300"},
		{amd64, "asm { \"nop\" outputs: imm(n: int64) }\ndiscard n", diagnostics.AsmInvalidRegister, "asm output cannot be imm"},
		{amd64, "asm { \"nop\" outputs: mem(n: int64) }\ndiscard n", diagnostics.AsmInvalidRegister, "asm output cannot be mem"},
		{amd64, `asm { "nop" outputs: reg }`, diagnostics.AsmInvalidRegister, "needs an alias and a type"},
		{amd64, `asm { "nop" inputs: vec(n: value) }`, diagnostics.AsmInvalidRegister, "vec is not a register"},
		{amd64, `asm { "nop" inputs: reg(n: value), rdi(n: value) }`, diagnostics.AsmInvalidContract, "alias n is already declared"},
		{amd64, `asm { "nop" inputs: reg(Calculate: value) symbols: Calculate(Calculate) }`, diagnostics.AsmInvalidContract, "already declared"},
		// Symbols.
		{amd64, `asm { "call {f}" symbols: f(Calculate) clobbers: rax, rcx, rdx, rsi, rdi, r8, r9, r10, r11, memory, flags }`, "", ""},
		{amd64, `asm { "leaq {t}(%rip), %rax" symbols: t(Table) clobbers: rax }`, "", ""},
		{amd64, `asm { "leaq {f}(%rip), %rax" symbols: f(getpid) clobbers: rax }`, "", ""},
		{amd64, `asm { "leaq {f}(%rip), %rax" symbols: f(Generic[int]) clobbers: rax }`, "", ""},
		{amd64, `asm { "nop" symbols: f(Missing) }`, "", "Missing"},
		{amd64, `asm { "nop" symbols: f(Twice) }`, diagnostics.AsmUndeclaredSymbol, "f is ambiguous: Twice has 2 overloads"},
		{amd64, `asm { "nop" symbols: f(Generic) }`, diagnostics.AsmUndeclaredSymbol, "generic function Generic"},
		{amd64, `asm { "nop" symbols: f(local) }`, diagnostics.AsmUndeclaredSymbol, "does not name a function or static storage"},
		{amd64, `asm { "call {t}" symbols: t(Table) }`, diagnostics.AsmControlFlow, "which is data"},
		{amd64, `asm { "call Calculate" symbols: f(Calculate) }`, diagnostics.AsmUndeclaredSymbol, "names Calculate"},
		{amd64, `asm { "jmp {f}" symbols: f(Calculate) }`, diagnostics.AsmControlFlow, "outside this asm"},
		// Stack.
		{amd64, `asm { "pushq %rbx\npopq %rbx" stack: 8 }`, "", ""},
		{amd64, `asm { "pushq %rbx\npopq %rbx" stack: 4 }`, diagnostics.AsmStackEffect, "uses 8 bytes of extra stack, but the contract says 4"},
		{amd64, `asm { "pushq %rbx" stack: 8 }`, diagnostics.AsmStackEffect, "ends with 8 bytes left"},
		{amd64, `asm { "nop" stack: -8 }`, diagnostics.AsmInvalidContract, "cannot be -8 bytes"},
		{amd64, `asm { "nop" stack: size }`, diagnostics.AsmInvalidContract, "known at compile time"},
		// A terminal asm.
		{amd64, `asm { ".Lagain:\njmp .Lagain" noreturn }`, "", ""},
		{amd64, `asm { "nop" noreturn }`, diagnostics.AsmControlFlow, "continues past its end"},
		{amd64, `asm { "ud2" outputs: rax(a: int64) noreturn }`, diagnostics.AsmInvalidContract, "noreturn has an output"},
		// Memory.
		{amd64, `asm { "rep movsb" inputs: rsi(source), rdi(local.Ptr), rcx(value) clobbers: rsi, rdi, rcx memory: read(source, size), write(local.Ptr, 8), readwrite(pair.Ptr, 16) }`, "", ""},
		{amd64, `asm { "nop" memory: write(local.Ptr, 16) }`, diagnostics.AsmInvalidContract, "has 16 bytes, but local.Ptr has 8"},
		{amd64, `asm { "nop" memory: read(local.Ptr, -1) }`, diagnostics.AsmInvalidContract, "cannot have -1 bytes"},
		{amd64, `asm { "nop" memory: write(fixed.Ptr, 8) }`, diagnostics.AsmInvalidContract, "fixed, which cannot change"},
		{amd64, `asm { "nop" memory: read(value, 8) }`, diagnostics.AsmInvalidRegisterOperandType, "needs an address, not int64"},
		{amd64, `asm { "nop" memory: read(source, ratio) }`, diagnostics.AsmInvalidRegisterOperandType, "needs a size in bytes, not float64"},
		{amd64, "let view: ref int64 := ref local\nasm { \"nop\" memory: write(local.Ptr, 8) }\ndiscard *view", "", "borrowed"},
	} {
		t.Run(test.target+" "+test.body, func(t *testing.T) {
			errs := asmSectionErrors(t, test.target, test.body)
			if test.id == "" && test.message == "" {
				if len(errs) != 0 {
					t.Fatal(errs)
				}
				return
			}
			if len(errs) != 1 || test.id != "" && (errs[0].ID != test.id || errs[0].Help == "") || !strings.Contains(errs[0].Message, test.message) || errs[0].Line < 17 {
				t.Fatalf("want %s %q, got %+v", test.id, test.message, errs)
			}
		})
	}
}

// An attribute of an asm removes only the effect it names, keeps its
// provenance, and cannot deny what a called function is known to do.
// Rules: rules/platform/inline_assembly.md — § 158.5; rules/analysis/effect_analysis.md — §§ 26–30, 67(5).
func TestAsmClaims(t *testing.T) {
	const helpers = `extern "C" fn getpid() c::int
fn Calculate() void {}
fn Deep() void { Fails() }
fn Fails() void { panic "no" }
fn Divide(value: int64) int64 { return 8 / value }
`
	for _, test := range []struct{ guarantee, attributes, asm, message string }{
		{"noBlock", "@noBlock", `asm "nop"`, ""},
		{"noBlock", "", `asm "nop"`, "asm with unknown blocking"},
		{"noBlock", "@noPanic @noAlloc", `asm "nop"`, "asm with unknown blocking"},
		{"noPanic", "@noPanic", `asm "call *%rax"`, ""},
		{"noPanic", "@noAlloc", `asm "call *%rax"`, "may-panic-unknown-callee"},
		{"noAlloc", "@noAlloc", `asm "call *%rax"`, ""},
		{"noAlloc", "@noPanic", `asm "call *%rax"`, "does not satisfy @noAlloc"},
		{"noPanic", "@noPanic", `asm { "call {f}" symbols: f(getpid) }`, ""},
		{"noPanic", "@noPanic", `asm { "call {f}" symbols: f(Calculate) }`, ""},
		{"noAlloc", "@noPanic", `asm { "call {f}" symbols: f(Fails) }`, "@noPanic is not true: this asm calls Fails, which may panic"},
		{"noAlloc", "@noPanic", `asm { "call {f}" symbols: f(Deep) }`, "Deep -> Fails"},
		{"noAlloc", "@noPanic", `asm { "leaq {f}(%rip), %rax" symbols: f(Fails) clobbers: rax }`, ""},
		{"noPanic", "", `asm { "call {f}" symbols: f(Fails) }`, "Fails"},
		{"noPanic", "@noPanic", `asm { "nop" inputs: rdi(Divide(value)) }`, "Divide"},
	} {
		source := "module main\n" + helpers + "@" + test.guarantee + "\nfn F(value: int64) void {\n  unsafe {\n    " + test.attributes + "\n    " + test.asm + "\n  }\n  discard value\n}\n"
		a, program, errs := analyzeAsmFor(t, "linux-amd64", source, target.CPUSelection{})
		if test.message == "" && len(errs) != 0 || test.message != "" && (len(errs) != 1 || !strings.Contains(errs[0].Message, test.message)) {
			t.Errorf("@%s: %s %s: want %q, got %v", test.guarantee, test.attributes, test.asm, test.message, errs)
		}
		if test.message != "" || test.attributes == "" {
			continue
		}
		function := program.Statements[len(program.Statements)-1].(*ast.FunctionDeclaration)
		nodes := a.CallGraph().NodesForDeclaration(function.Name.Token)
		if len(nodes) != 1 {
			t.Fatal(nodes)
		}
		direct := a.TrustProvenance(nodes[0].ID).Direct
		if len(direct) != 1 || !slices.Equal(direct[0].TrustedClaims, []string{strings.TrimPrefix(test.attributes, "@")}) {
			t.Errorf("%s: no provenance: %+v", test.attributes, direct)
		}
	}
}

// The declared stack of an asm adds to its frame, and also to a function that
// it calls. An opaque asm has unknown stack use, whatever it claims.
// Rules: rules/platform/inline_assembly.md — § 158.3;
// rules/analysis/stack_analysis.md — "Call-path composition", "Unknown".
func TestAsmStackComposition(t *testing.T) {
	for _, test := range []struct {
		asm  string
		want int64 // -1 is unknown
	}{
		{`asm "nop"`, 100},
		{`asm { "pushq %rax\npopq %rax" stack: 8 }`, 108},
		{`asm { "subq $16, %rsp\ncall {f}\naddq $16, %rsp" stack: 16 symbols: f(Leaf) }`, 146},
		{`@noPanic asm "call *%rax"`, -1},
		{`@noPanic asm { "call *%rax" stack: 16 }`, -1},
	} {
		a, _, errs := analyzeAsmFor(t, "linux-amd64", "module main\nfn Leaf() void {}\nfn F() void {\n  unsafe {\n    "+test.asm+"\n  }\n}\n", target.CPUSelection{})
		if len(errs) != 0 {
			t.Fatal(errs)
		}
		graph, err := a.CallGraph().ForCompilationPlan(CallGraphScope{Module: "main", CompilationPlan: "plan", CompilerModel: "model"})
		if err != nil {
			t.Fatal(err)
		}
		frames := &StackSummaryStore{}
		for _, node := range graph.Nodes() {
			size := int64(100)
			if node.Name == "Leaf" {
				size = 30
			}
			bound, _ := NewExactStackBound(big.NewInt(size))
			if err := frames.RecordSemantic(SemanticStackSummary{Callable: node.ID, CompilationPlanID: "plan", OwnFrame: bound, TransitiveMaximum: bound}); err != nil {
				t.Fatal(err)
			}
		}
		for _, summary := range ComposeSemanticStackSummaries(graph, frames, "plan") {
			node, _ := graph.Node(summary.Callable)
			if node.Name != "F" {
				continue
			}
			bytes, finite := summary.TransitiveMaximum.Bytes()
			if finite != (test.want >= 0) || finite && bytes.Int64() != test.want {
				t.Errorf("%s: %v, want %d", test.asm, summary.TransitiveMaximum, test.want)
			}
		}
	}
}

// Nothing runs after noreturn, and the memory section decides which proofs an
// asm ends.
// Rules: rules/platform/inline_assembly.md — §§ 113, 158.4, 158.6.
func TestAsmFlowAndProofs(t *testing.T) {
	run := func(source string) []Error {
		_, _, errs := analyzeAsmFor(t, "linux-amd64", source, target.CPUSelection{})
		return withoutUnused(errs)
	}
	if errs := run("module main\nfn F() int64 {\n  unsafe { asm { \"1: jmp 1b\" noreturn } }\n}\n"); len(errs) != 0 {
		t.Error(errs)
	}
	if errs := run("module main\nfn F() int64 {\n  unsafe { asm { \"1: jmp 1b\" noreturn }\n  return 1 }\n}\n"); len(errs) != 1 || errs[0].ID != diagnostics.UnreachableStatement {
		t.Error(errs)
	}
	const proof = "module main\n@noPanic\nfn F(pointer: RawPtr[byte]) void {\n  let mut value: int64 := 1\n  if value > 0 {\n    unsafe { asm { \"nop\" ASM } }\n    assert value > 0\n  }\n}\n"
	for asm, kept := range map[string]bool{
		"inputs: rdi(value.Ptr)":                               false,
		"inputs: rdi(value.Ptr) memory: read(value.Ptr, 8)":    true,
		"inputs: rdi(value.Ptr) memory: write(value.Ptr, 8)":   false,
		"memory: readwrite(value.Ptr, 8)":                      false,
		"memory: read(pointer, 1)":                             true,
		"memory: read(value.Ptr, 8) clobbers: memory, rcx, r8": false,
	} {
		if errs := run(strings.Replace(proof, "ASM", asm, 1)); (len(errs) == 0) != kept {
			t.Errorf("%s: %v", asm, errs)
		}
	}
}
