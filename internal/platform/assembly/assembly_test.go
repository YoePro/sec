package assembly

import (
	"reflect"
	"strings"
	"testing"
)

var (
	linuxAMD64 = Target{OS: "linux", Arch: "amd64", Features: []string{"sse2"}, Hosted: true}
	linuxARM64 = Target{OS: "linux", Arch: "arm64", Features: []string{"neon"}, Hosted: true}
	macARM64   = Target{OS: "macos", Arch: "arm64", Features: []string{"neon"}, Hosted: true}
	linuxARMv7 = Target{OS: "linux", Arch: "armv7", Hosted: true}
	cortexM4   = Target{OS: "baremetal", Arch: "cortex-m4"}
	linuxRV64  = Target{OS: "linux", Arch: "riscv64", Hosted: true}
	bareRV32   = Target{OS: "baremetal", Arch: "riscv32"}
)

// Every register belongs to one target, with its own width and owner.
// Rules: rules/platform/inline_assembly.md — §§ 18–20, 24, 40–41, 73, 138.
func TestRegisters(t *testing.T) {
	for _, test := range []struct {
		target Target
		class  Class
		bits   int64
		names  string
	}{
		{linuxAMD64, General, 64, "rax rbp r8 r15"},
		{linuxAMD64, General, 32, "eax r8d"},
		{linuxAMD64, General, 16, "ax si r15w"},
		{linuxAMD64, General, 8, "al sil bpl r9b"},
		{linuxAMD64, ScalarFloat, 128, "xmm0 xmm15"},
		{linuxAMD64, MachineState, 0, "flags mxcsr fpsr dirflag ymm3 zmm31 xmm16 k7"},
		{linuxAMD64, Memory, 0, "memory"},
		{linuxAMD64, Reserved, 0, "rsp esp rip"},
		{linuxAMD64, 0, 0, "x0 r0 r7 r16 r08 r8x rxx xmm32 k8 cc RAX"},
		{linuxARM64, General, 64, "x0 x18 x28 x30 lr"},
		{linuxARM64, General, 32, "w0 w30"},
		{linuxARM64, ScalarFloat, 64, "d0 d31"},
		{linuxARM64, ScalarFloat, 32, "s0 s31"},
		{linuxARM64, MachineState, 0, "v0 q31 flags fpsr"},
		{linuxARM64, Reserved, 0, "sp wsp x29 fp xzr"},
		{macARM64, Reserved, 0, "x18 w18"},
		{linuxARM64, 0, 0, "rax x31 r0 d32"},
		{linuxARMv7, General, 32, "r0 r7 r10 r12 ip lr"},
		{linuxARMv7, Reserved, 0, "sp r13 pc r15 r11 fp"},
		{linuxARMv7, ScalarFloat, 64, "d0 d15"},
		{cortexM4, General, 32, "r0 r11"},
		{cortexM4, Reserved, 0, "r7 sp"},
		{cortexM4, ScalarFloat, 32, "s0 s31"},
		{cortexM4, 0, 0, "d0 x0 rax"},
		{Target{OS: "baremetal", Arch: "cortex-m0"}, 0, 0, "s0 d0"},
		{linuxRV64, General, 64, "x10 a0 a7 t0 t6 s1 s11 ra"},
		{bareRV32, General, 32, "x10 a0"},
		{linuxRV64, Reserved, 0, "zero x0 sp x2 gp tp s0 fp"},
		{linuxRV64, 0, 0, "flags a8 t7 s12 x32"},
		{Target{OS: "unknown", Arch: "wasm32"}, 0, 0, "memory rax"},
	} {
		for _, name := range strings.Fields(test.names) {
			register, known := test.target.Register(name)
			if register.Class != test.class || register.Bits != test.bits || known != (test.class != 0) || (register.Class == Reserved) != (register.Reason != "") {
				t.Errorf("%s %s: %+v", test.target, name, register)
			}
		}
	}
	for _, pair := range []struct {
		target      Target
		left, right string
		overlap     bool
	}{
		{linuxAMD64, "rax", "eax", true}, {linuxAMD64, "rax", "al", true}, {linuxAMD64, "xmm3", "ymm3", true}, {linuxAMD64, "rax", "rbx", false},
		{linuxARM64, "x3", "w3", true}, {linuxARM64, "d3", "s3", true}, {linuxARM64, "d1", "s2", false},
		{linuxARMv7, "d1", "s2", true}, {linuxARMv7, "s3", "d1", true}, {linuxARMv7, "d1", "s4", false}, {linuxRV64, "a0", "x10", true},
	} {
		left, _ := pair.target.Register(pair.left)
		right, _ := pair.target.Register(pair.right)
		if Overlap(left, right) != pair.overlap || Overlap(right, left) != pair.overlap {
			t.Errorf("%s %s/%s", pair.target, pair.left, pair.right)
		}
	}
}

// Statements, labels and offsets follow the assembler's own comment and
// separator rules, so no directive hides from the check.
// Rules: rules/platform/inline_assembly.md — §§ 10–11, 66, 127.
func TestScan(t *testing.T) {
	for _, test := range []struct {
		target     Target
		text       string
		statements string
		labels     string
	}{
		{linuxAMD64, "nop; nop # x; y\nlock xaddq %rax, (%rdi)", "nop|nop|xaddq", ""},
		{linuxAMD64, "1: 2:\tnop /* ; .globl x */ ; jmp 1b", "nop|jmp", "1|2"},
		{linuxAMD64, `.ascii "a;b#c\";"; nop`, ".ascii|nop", ""},
		{linuxAMD64, "{vex} vaddps %ymm0, %ymm1, %ymm2", "vaddps", ""},
		{linuxAMD64, ".Lx = 4\n.LX: RET", ".set|ret", ".LX"},
		{linuxARM64, "mov x0, #1; nop // ; b x", "mov|nop", ""},
		{linuxARM64, "add x0, x0, :lo12:value", "add", ""},
		{macARM64, "nop ; .globl x\nnop %% nop", "nop|nop|nop", ""},
		{linuxARMv7, "mov r0, #1 @ ; b x\nnop", "mov|nop", ""},
		{linuxRV64, "li a0, 1 # x\nnop", "li|nop", ""},
		{linuxAMD64, " \n;;\n", "", ""},
	} {
		template := test.target.Scan(test.text)
		var statements, labels []string
		for _, statement := range template.Statements {
			statements = append(statements, statement.Name)
			if statement.Name != ".set" && !strings.HasPrefix(test.text[statement.OperandOffset:], statement.Operands) {
				t.Errorf("%q: %q is not at %d", test.text, statement.Operands, statement.OperandOffset)
			}
		}
		for _, label := range template.Labels {
			labels = append(labels, label.Name)
			if !strings.HasPrefix(test.text[label.Offset:], label.Name) {
				t.Errorf("%q: label %q is not at %d", test.text, label.Name, label.Offset)
			}
		}
		if strings.Join(statements, "|") != test.statements || strings.Join(labels, "|") != test.labels || template.Unterminated >= 0 {
			t.Errorf("%q: %q %q %d", test.text, statements, labels, template.Unterminated)
		}
	}
	for _, text := range []string{"nop /* x", `.ascii "x`} {
		if _, violations := linuxAMD64.Check(text); len(violations) == 0 || violations[0].Rule != BadTemplate {
			t.Errorf("%q: %+v", text, violations)
		}
	}
}

// Ordinary asm enters at its start and leaves at its end, keeps the stack
// pointer, and creates no part of the object file.
// Rules: rules/platform/inline_assembly.md — §§ 62–70, 72–93, 141–144.
func TestCheck(t *testing.T) {
	all := []Target{linuxAMD64, linuxARM64, linuxARMv7, cortexM4, linuxRV64, bareRV32}
	x86Only, a64Only, armOnly, m4Only, rvOnly := all[:1], all[1:2], all[2:4], all[3:4], all[4:]
	for _, test := range []struct {
		targets []Target
		rule    Rule // 0 accepts
		texts   []string
	}{
		{all, 0, []string{"nop", "", "1:\nnop\n.p2align 2\n2:", ".Lloop: nop", ".byte 1, 2", ".Lsize = 4\n.long .Lsize", ".rept 3\nnop\n.endr"}},
		{all, ForbiddenDirective, []string{
			".globl x", ".global x", ".weak x", ".hidden x", ".type x, 1", ".size x, 4", ".comm x, 4", ".section .text", ".text", ".data", ".pushsection .x", ".popsection", ".org 8",
			`.include "x"`, `.incbin "x"`, ".cfi_startproc", ".loc 1 1", ".arch x", ".cpu x", ".option push", ".code32", ".thumb", ".macro x", ".unknown", "name: nop", "x = 4", ".set x, 4", "nop\n\t.GLOBL x"}},
		{all, UndeclaredSymbol, []string{".long value", ".quad value + 4"}},
		{all, ControlFlow, []string{".long .Lmissing"}},

		{x86Only, 0, []string{"jmp 1f\n1:", "1: jnz 1b", "1: loop 1b", "call *%rax", "callq *(%rbx)", "movq %rsp, %rax", "cmpq %rax, %rsp", "movq %rax, 8(%rsp)", "syscall", "lock cmpxchgq %rcx, (%rdi)",
			"leaq .Ldata(%rip), %rax\njmp 1f\n.Ldata: .long 1\n1:", "xbegin 1f\n1:", "jmp .", "movabsq $0x1b, %rax", "int $0x80", "verw %ax"}},
		{x86Only, ControlFlow, []string{"ret", "retq", "rep ret", "retq $8", "iretq", "sysretq", "lret", "jmp foo", "jmp *%rax", "jne foo", "jmp 1b\n1:", "jmp 1f", "1: jmp 1f", "jmp 0x1000", "ljmp *(%rax)", "jmp .+4", "jmp .Lnone"}},
		{x86Only, StackEffect, []string{"pushq %rax", "popq %rax", "pushfq", "enter $8, $0", "leave", "subq $8, %rsp", "movq %rax, %rsp", "xchgq %rsp, %rax", "call 1f\n1:"}},
		{x86Only, UndeclaredSymbol, []string{"call malloc", "callq malloc@PLT", "leaq value(%rip), %rax", "movq $value, %rax", "movq value@GOTPCREL(%rip), %rax"}},
		{x86Only, Unavailable, []string{"cli", "hlt", "movq %rax, %cr3", "movq %cr0, %rax", "wrmsr", "outb %al, %dx", "lgdt (%rax)", "vmlaunch", "popcntq %rax, %rax", "vaddps %ymm0, %ymm1, %ymm2",
			"vpaddd %zmm0, %zmm1, %zmm2", "vaddps %xmm0, %xmm1, %xmm2{%k1}", "pshufb %xmm0, %xmm1", "vfmadd213ps %xmm0, %xmm1, %xmm2", "aesenc %xmm0, %xmm1", "crc32b %al, %eax", "tzcntl %eax, %eax", "cmpxchg16b (%rdi)"}},

		{a64Only, 0, []string{"cbz x0, 1f\n1:", "1: b.ne 1b", "tbnz x0, #3, 1f\n1:", "blr x9", "bl 1f\n1:", "add x0, sp, #16", "str x0, [sp, #8]", "stp x0, x1, [sp]", "cmp sp, x0", "svc #0", "mrs x0, cntvct_el0", "msr nzcv, x0",
			"adr x0, .Ldata\nb 1f\n.Ldata: .long 1\n1:", "ldr x0, [x1]", "dmb ish", "prfm pldl1keep, [x0]"}},
		{a64Only, ControlFlow, []string{"ret", "ret x3", "retaa", "eret", "br x0", "b foo", "b.eq foo", "cbnz x0, foo"}},
		{a64Only, StackEffect, []string{"sub sp, sp, #16", "mov sp, x0", "stp x0, x1, [sp, #-16]!", "ldp x0, x1, [sp], #16"}},
		{a64Only, UndeclaredSymbol, []string{"bl malloc", "adrp x0, value", "ldr x0, =value", "add x0, x0, :lo12:value", "ldr x0, value"}},
		{a64Only, Unavailable, []string{"msr daifset, #2", "mrs x0, sctlr_el1", "tlbi vmalle1", "hvc #0", "crc32b w0, w0, w1", "ldadd x0, x1, [x2]", "casal x0, x1, [x2]", "sdot v0.4s, v1.16b, v2.16b", "aese v0.16b, v1.16b"}},

		{armOnly, 0, []string{"bne 1f\n1:", "1: ble 1b", "bls 1f\n1:", "blx r3", "str r0, [sp, #4]", "add r0, sp, #4", "svc #0", "dmb", "bic r0, r0, r1", "bfi r0, r1, #0, #4"}},
		{armOnly, ControlFlow, []string{"bx lr", "mov pc, lr", "pop {r4, pc}", "bx r3", "ldr pc, [r0]", "tbb [pc, r0]", "subs pc, lr, #4", "b foo", "rfeia r0"}},
		{armOnly, StackEffect, []string{"push {r4}", "pop {r4}", "sub sp, sp, #8", "vpush {s0}", "str r0, [sp, #-4]!", "ldmia sp!, {r4}"}},
		{armOnly, UndeclaredSymbol, []string{"bl malloc", "ldr r0, =value", "movw r0, #:lower16:value"}},
		{m4Only, 0, []string{"cpsid i", "cpsie i", "wfi", "mrs r0, primask", "msr basepri, r0"}},
		{m4Only, StackEffect, []string{"msr psp, r0"}},
		{armOnly[:1], Unavailable, []string{"cpsid i", "smc #0", "msr cpsr_c, r0"}},

		{rvOnly, 0, []string{"bnez a0, 1f\n1:", "1: j 1b", "jalr a5", "addi a0, sp, 8", "sw a0, 4(sp)", "ecall", "csrr a0, cycle", "jal x0, 1f\n1:", "fence rw, rw"}},
		{rvOnly, ControlFlow, []string{"ret", "mret", "sret", "jr ra", "jr a0", "jalr x0, 0(ra)", "j foo", "beqz a0, foo", "tail foo"}},
		{rvOnly, StackEffect, []string{"addi sp, sp, -16", "mv sp, a0", "cm.push {ra}, -16"}},
		{rvOnly, UndeclaredSymbol, []string{"call malloc", "jal malloc", "la a0, value", "lui a0, %hi(value)", "lw a0, value"}},
		{rvOnly[:1], Unavailable, []string{"csrw mstatus, a0", "csrr a0, mhartid", "wfi", "sfence.vma zero, zero"}},
		{rvOnly[1:], 0, []string{"csrw mstatus, a0", "wfi", "csrci mstatus, 8"}},
	} {
		for _, target := range test.targets {
			for _, text := range test.texts {
				_, violations := target.Check(text)
				if test.rule == 0 {
					if len(violations) != 0 {
						t.Errorf("%s %q: %+v", target, text, violations)
					}
					continue
				}
				if len(violations) != 1 || violations[0].Rule != test.rule || violations[0].Message == "" || violations[0].Help == "" || violations[0].Offset+violations[0].Width > len(text) {
					t.Errorf("%s %q: want rule %d, got %+v", target, text, test.rule, violations)
				}
			}
		}
	}
}

// The plan's CPU decides what is available, not the assembler.
// Rules: rules/platform/inline_assembly.md — §§ 91–93, 144.
func TestFeaturesFollowThePlan(t *testing.T) {
	target := linuxAMD64
	target.Features = []string{"avx", "avx2", "popcnt"}
	for text, accepted := range map[string]bool{"popcntq %rax, %rax": true, "vaddps %ymm0, %ymm1, %ymm2": true, "vpaddd %ymm0, %ymm1, %ymm2": true, "vfmadd213ps %ymm0, %ymm1, %ymm2": false} {
		if _, violations := target.Check(text); (len(violations) == 0) != accepted {
			t.Errorf("%q: %+v", text, violations)
		}
	}
	target.Hosted = false
	if _, violations := target.Check("cli; hlt"); len(violations) != 0 {
		t.Errorf("a program with machine privilege: %+v", violations)
	}
}

// A template says when it is opaque, never that it lacks an effect.
// Rules: rules/platform/inline_assembly.md — §§ 81, 89–90, 105.
func TestFacts(t *testing.T) {
	for text, want := range map[string]Facts{"nop": {}, "call *%rax": {Calls: true}, ".byte 0x90": {RawEncoding: true}, ".p2align 4": {}} {
		if facts, _ := linuxAMD64.Check(text); !reflect.DeepEqual(facts, want) {
			t.Errorf("%q: %+v", text, facts)
		}
	}
	dialects := map[string]bool{}
	for _, target := range []Target{linuxAMD64, linuxARM64, cortexM4, linuxRV64, {OS: "unknown", Arch: "wasm32"}} {
		dialects[target.Dialect()] = true
	}
	if len(dialects) != 5 || !dialects[""] {
		t.Error(dialects)
	}
}
