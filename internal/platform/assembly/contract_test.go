package assembly

import (
	"math/big"
	"reflect"
	"testing"
)

func contractOf(stack int64, aliases map[string]Alias) Contract {
	contract := Contract{Aliases: aliases}
	if stack >= 0 {
		contract.Stack = big.NewInt(stack)
	}
	return contract
}

// A stack contract permits what it declares, and a certain breach is an error.
// Rules: rules/platform/inline_assembly.md — §§ 72–76, 158.3.
func TestStackContract(t *testing.T) {
	aliases := map[string]Alias{"f": {Callable: true}, "n": {Class: ImmediateOperand, Value: big.NewInt(32)}}
	for _, test := range []struct {
		target Target
		stack  int64
		text   string
		valid  bool
	}{
		{linuxAMD64, 8, "pushq %rbx\npopq %rbx", true},
		{linuxAMD64, 0, "nop", true},
		{linuxAMD64, 0, "", true},
		{linuxAMD64, 0, "pushq %rbx\npopq %rbx", false},
		{linuxAMD64, 8, "pushq %rbx\npushq %rcx\npopq %rcx\npopq %rbx", false},
		{linuxAMD64, 16, "pushq %rbx", false},
		{linuxAMD64, 16, "popq %rbx\npushq %rbx", false},
		{linuxAMD64, 32, "subq $32, %rsp\nleaq 32(%rsp), %rsp", true},
		{linuxAMD64, 32, "subq {n}, %rsp\naddq {n}, %rsp", true},
		{linuxAMD64, 16, "subq {n}, %rsp\naddq {n}, %rsp", false},
		{linuxAMD64, 8, "testq %rax, %rax\njz 1f\npushq %rax\npopq %rax\n1:", true},
		{linuxAMD64, 8, "testq %rax, %rax\njz 1f\npushq %rax\n1:\nnop", true}, // the depth is not certain
		{linuxAMD64, 64, "movq %rsp, %rbx\nandq $-16, %rsp\ncall {f}\nmovq %rbx, %rsp", true},
		{linuxAMD64, 16, "call {f}", true},
		{linuxAMD64, 16, "pushq %rax\ncall {f}\npopq %rax", false},
		{linuxAMD64, 16, "subq $16, %rsp\ncall {f}\naddq $16, %rsp", true},
		{linuxAMD64, 8, "call 1f\n1: popq %rax", true},
		{linuxARM64, 16, "str x0, [sp, #-16]!\nldr x0, [sp], #16", true},
		{linuxARM64, 16, "sub sp, sp, #8\nadd sp, sp, #8", false},
		{linuxARM64, 16, "stp x0, x1, [sp, #-32]!\nldp x0, x1, [sp], #32", false},
		{linuxARMv7, 12, "push {r4-r5, lr}\npop {r4-r5, lr}", true},
		{linuxARMv7, 8, "push {r4-r5, lr}\npop {r4-r5, lr}", false},
		{linuxARMv7, 4, "push {r4}\nbl {f}\npop {r4}", false},
		{linuxRV64, 16, "addi sp, sp, -16\naddi sp, sp, 16", true},
		{linuxRV64, 16, "addi sp, sp, -16", false},
		{cortexM4, 64, "msr psp, r0", false},
	} {
		_, violations := test.target.CheckContract(test.text, contractOf(test.stack, aliases))
		if (len(violations) == 0) != test.valid {
			t.Errorf("%s stack %d %q: %+v", test.target, test.stack, test.text, violations)
		}
		for _, violation := range violations {
			if violation.Rule != StackEffect || violation.Help == "" || violation.Offset+violation.Width > len(test.text) {
				t.Errorf("%q: %+v", test.text, violation)
			}
		}
	}
}

// Only an asm that certainly reaches its end contradicts noreturn.
// Rules: rules/platform/inline_assembly.md — §§ 62–66, 158.4.
func TestNoReturnContract(t *testing.T) {
	for _, test := range []struct {
		target Target
		text   string
		rule   Rule
	}{
		{linuxAMD64, ".Lagain:\njmp .Lagain", 0},
		{linuxAMD64, "movl $60, %eax\nsyscall", 0},
		{linuxAMD64, "ud2", 0},
		{linuxAMD64, "1: subl $1, %ecx\njnz 1b", 0},
		{linuxAMD64, "call {f}", 0},
		{linuxAMD64, "nop", Returns},
		{linuxAMD64, "jz 1f\nnop\n1:", Returns},
		{linuxAMD64, "ret", ControlFlow},
		{linuxAMD64, "jmp {f}", ControlFlow},
		{linuxARM64, "1: wfe\nb 1b", 0},
		{linuxARM64, "mov x0, #1", Returns},
		{linuxRV64, "1: j 1b", 0},
		{linuxARMv7, "1: b 1b", 0},
	} {
		_, violations := test.target.CheckContract(test.text, Contract{NoReturn: true, Aliases: map[string]Alias{"f": {Callable: true}}})
		if test.rule == 0 && len(violations) != 0 || test.rule != 0 && (len(violations) != 1 || violations[0].Rule != test.rule) {
			t.Errorf("%s %q: %+v", test.target, test.text, violations)
		}
	}
}

// Only declared aliases are placeholders, and each fits where it stands.
// Rules: rules/platform/inline_assembly.md — §§ 158.2, 158.7.
func TestAliasContract(t *testing.T) {
	aliases := map[string]Alias{
		"f": {Callable: true}, "table": {}, "src": {Class: RegisterOperand},
		"small": {Class: ImmediateOperand, Value: big.NewInt(8)}, "big": {Class: ImmediateOperand, Value: new(big.Int).Lsh(big.NewInt(1), 40)},
	}
	contract := Contract{Aliases: aliases}
	for _, test := range []struct {
		target Target
		text   string
		rule   Rule
	}{
		{linuxAMD64, "shlq {small}, {src}\nmovabsq {big}, %rax", 0},
		{linuxAMD64, "shlq {big}, {src}", InvalidImmediate},
		{linuxAMD64, "addq {big}, {src}", InvalidImmediate},
		{linuxAMD64, "leaq {table}(%rip), %rax", 0},
		{linuxAMD64, "{src} %rax", BadTemplate},
		{linuxAMD64, "{vex} vaddps %xmm0, %xmm1, %xmm2", Unavailable},
		{linuxAMD64, "call {table}", ControlFlow},
		{linuxAMD64, "call {src}", ControlFlow},
		{linuxAMD64, "call *{src}", 0},
		{linuxAMD64, "call f", UndeclaredSymbol},
		{linuxARM64, "lsl x0, x0, {small}", 0},
		{linuxARM64, "lsl x0, x0, {big}", InvalidImmediate},
		{linuxARM64, "adrp x0, {table}\nadd x0, x0, :lo12:{table}", 0},
		{linuxARM64, "bl {f}", 0},
		{linuxARMv7, "mov r0, {big}", InvalidImmediate},
		{linuxARMv7, "push {r4}", StackEffect},
		{linuxRV64, "slli a0, a0, {big}", InvalidImmediate},
	} {
		facts, violations := test.target.CheckContract(test.text, contract)
		if test.rule == 0 && len(violations) != 0 || test.rule != 0 && (len(violations) != 1 || violations[0].Rule != test.rule) {
			t.Errorf("%s %q: %+v", test.target, test.text, violations)
		}
		if facts.Calls != (test.text == "call *{src}") {
			t.Errorf("%q: %+v", test.text, facts)
		}
	}
	if facts, _ := linuxAMD64.CheckContract("call {f}\ncall {f}", contract); !reflect.DeepEqual(facts, Facts{CalledSymbols: []string{"f"}}) {
		t.Errorf("%+v", facts)
	}
	places := contract.Placeholders("vaddps %ymm0{%k1}, {src}, { src }{f}")
	if len(places) != 2 || places[0].Alias != "src" || places[1].Alias != "f" {
		t.Errorf("%+v", places)
	}
	if linuxRV64.RegisterWidths(true) != nil || !reflect.DeepEqual(linuxARM64.RegisterWidths(false), []int64{32, 64}) || bareRV32.PointerBits() != 32 {
		t.Error("register widths")
	}
}
