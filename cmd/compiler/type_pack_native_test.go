package main

import (
	"os"
	"path/filepath"
	"testing"

	"sec/internal/testsupport"
)

// Type packs of another module specialize in the using module, owned elements
// included; the program names its failing case by its exit status.
// Rules: rules/declarations/functions.md — § 38A(4), (6)-(7), (9);
// rules/compiler/monomorphization.md — §§ 6.4, 9.1.
func TestImportedTypePacksRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/imported_type_packs/main.sec"); err != nil {
		t.Fatalf("imported_type_packs: status = %v, want 0", err)
	}
}

// Integer enums cross a module boundary as arguments and results, in user
// modules and in core's byte.ToString(format).
// Rules: rules/memory/layout.md — § 14(6); rules/compiler/linking.md — § 15.
func TestImportedEnumArgumentsRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/imported_enum_arguments/main.sec"); err != nil {
		t.Fatalf("imported_enum_arguments: status = %v, want 0", err)
	}
}

// thirtyTwoBitHeap is the C library a freestanding i386 program needs for
// strings and dynamic arrays: a heap that is never reused. No fixture here
// formats or parses a float, so those entries trap.
const thirtyTwoBitHeap = `
	.text
	.globl malloc, free, snprintf, strtod, strtof, memcpy, memmove, memset, memcmp
malloc:
	movl 4(%esp), %ecx
	addl $15, %ecx
	andl $-16, %ecx
	movl next, %eax
	addl %eax, %ecx
	movl %ecx, next
	ret
free:
	ret
memcpy:
memmove:
	pushl %esi
	pushl %edi
	movl 12(%esp), %edi
	movl 16(%esp), %esi
	movl 20(%esp), %ecx
	movl %edi, %eax
	cmpl %esi, %edi
	jbe 1f
	leal -1(%edi,%ecx), %edi
	leal -1(%esi,%ecx), %esi
	std
1:	rep movsb
	cld
	popl %edi
	popl %esi
	ret
memset:
	pushl %edi
	movl 8(%esp), %edi
	movl 12(%esp), %eax
	movl 16(%esp), %ecx
	rep stosb
	movl 8(%esp), %eax
	popl %edi
	ret
memcmp:
	pushl %esi
	pushl %edi
	movl 12(%esp), %esi
	movl 16(%esp), %edi
	movl 20(%esp), %ecx
	xorl %eax, %eax
	cmpl %eax, %eax
	repe cmpsb
	je 2f
	movzbl -1(%esi), %eax
	movzbl -1(%edi), %ecx
	subl %ecx, %eax
2:	popl %edi
	popl %esi
	ret
snprintf:
strtod:
strtof:
	ud2
	.data
	.p2align 4
next:
	.long heap
	.bss
	.p2align 4
heap:
	.zero 1048576
`

// The pack fixtures reach the same values on the 32-bit plan: a loop over a
// reference or owned pack, constant indexes, forwards and element cleanup.
// Rules: rules/declarations/functions.md — § 38A(5)-(7), (9)(4);
// rules/control-flow/flowcontrol_for.md — § 13A.
func TestTypePacksRunOnThirtyTwoBitPlan(t *testing.T) {
	runFixturesOnThirtyTwoBitPlan(t, "owned_type_packs", "constrained_type_packs", "type_pack_demand", "nocopy_arguments")
}

// Text built from arrays has 32-bit counts and offsets on a 32-bit plan, and a
// conversion proven by its value interval is proven for that plan's int.
// Rules: rules/library/core-library.md — § 5.2; rules/types/types.md — §§ 25(7), 25.1(2).
func TestStringArraysRunOnThirtyTwoBitPlan(t *testing.T) {
	runFixturesOnThirtyTwoBitPlan(t, "utf8_decoding", "guarded_conversions", "whole_owner_arguments")
}

// runFixturesOnThirtyTwoBitPlan runs native fixtures with the freestanding
// 32-bit heap.
// Rules: rules/platform/target_profiles.md — § 41A.
func runFixturesOnThirtyTwoBitPlan(t *testing.T, fixtures ...string) {
	t.Helper()
	builtins := thirtyTwoBitToolchain(t)
	heap := filepath.Join(t.TempDir(), "heap.s")
	if err := os.WriteFile(heap, []byte(thirtyTwoBitHeap), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		if err := runThirtyTwoBitProgram(t, builtins, "../../testdata/build/native/"+fixture+".sec", heap); err != nil {
			t.Errorf("%s: 32-bit status = %v, want 0", fixture, err)
		}
	}
}
