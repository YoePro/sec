package main

import (
	"regexp"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

var (
	// llvmConstantIndex matches an address whose every offset is a constant.
	llvmConstantIndex = regexp.MustCompile(`getelementptr inbounds( nuw)? (\(i8, ptr @[^,]+(, i\d+ \d+)+\)|[^,]+, ptr [^,]+(, i\d+ \d+)+)`)
	// llvmHiddenRuntime names what a value without a dynamic domain never needs.
	llvmHiddenRuntime = regexp.MustCompile(`global_[cd]tors|atexit|personality|landingpad|\binvoke\b|epoch|__sec_arena|@(malloc|calloc|realloc|mmap)\b`)
	llvmForbiddenFact = regexp.MustCompile(`\b(nonnull|dereferenceable(_or_null)?|nsw|exact|disjoint|nneg|nnan|ninf|nsz|arcp|afn|reassoc|range)\b|!(tbaa|range|nonnull|noalias|alias\.scope|invariant\.\w+)\b|@llvm\.(assume|lifetime|invariant)`)
)

// ownLLVM is the emitted module without LLVM's own intrinsic declarations,
// their attribute groups and the text of constants.
// Rules: rules/compiler/semantic_ir.md — backend facts come from proven facts.
func ownLLVM(module string) string {
	var own []string
	for _, line := range strings.Split(module, "\n") {
		if strings.HasPrefix(line, "attributes #") || strings.HasPrefix(line, "declare ") && strings.Contains(line, "@llvm.") || strings.HasPrefix(line, "@__sec_str") {
			continue
		}
		own = append(own, line)
	}
	return strings.Join(own, "\n")
}

// llvmOf emits the LLVM IR of one native fixture.
// Rules: rules/compiler/compiler_pipeline.md — lowering boundaries.
func llvmOf(t *testing.T, name string) string {
	t.Helper()
	module, stderr, code := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/build/native/"+name+".sec", "-o", "-")
	if code != 0 || module == "" {
		t.Fatalf("%s: code %d, stderr:\n%s", name, code, stderr)
	}
	return ownLLVM(module)
}

// The emitted LLVM IR promises only what the compiler established itself: the
// caller's fresh result storage is unaliased, and a field or lane address with
// a constant offset stays inside its object. Checked arithmetic, references,
// raw pointers, floats and loads carry no further assumption.
// Rules: rules/memory/reference_model.md — backend assumptions;
// rules/memory/raw_pointers.md — § 33; rules/compiler/semantic_ir.md.
func TestLLVMPromisesNoMoreThanItsFacts(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for _, name := range []string{
		"add", "unsigned", "decimal_arithmetic", "floats", "static_tagged_values", "raw_pointer_aggregates",
		"receiver_field_updates", "arena_reference_arguments", "variadic_packs", "generic_owned_unions", "string_values",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			module := llvmOf(t, name)
			if found := llvmForbiddenFact.FindString(module); found != "" {
				t.Errorf("LLVM IR assumes %q", found)
			}
			for _, line := range strings.Split(module, "\n") {
				if strings.Count(line, "noalias") != strings.Count(line, "noalias sret(") {
					t.Errorf("noalias outside the caller's result storage: %s", line)
				}
				if strings.Count(line, "getelementptr inbounds") != len(llvmConstantIndex.FindAllString(line, -1)) {
					t.Errorf("inbounds address with a computed offset: %s", line)
				}
				if strings.Contains(strings.ReplaceAll(line, "inbounds nuw", ""), " nuw ") {
					t.Errorf("nuw arithmetic: %s", line)
				}
			}
		})
	}
}

// Sec code around a foreign call or callback never starts, catches or resumes
// an unwind: a panic ends the program where it happens.
// Rules: rules/platform/ffi.md — § 41; rules/errors/panic.md — §§ 11(5), 19, 27(8).
func TestForeignBoundariesNeverUnwind(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	unwinding := regexp.MustCompile(`personality|landingpad|\binvoke\b|\bresume\b|cleanuppad|catchswitch|_Unwind_|__cxa_|setjmp|longjmp`)
	for _, name := range []string{"foreign_callbacks", "foreign_callback_panics", "foreign_owner_transfer", "foreign_variadics"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if found := unwinding.FindString(llvmOf(t, name)); found != "" {
				t.Errorf("LLVM IR contains %q", found)
			}
		})
	}
}

// A program whose references and ownership are proven carries no handle,
// generation or domain support, no teardown registry and no unwinding runtime.
// Rules: rules/memory/reference_model.md — runtime support;
// rules/memory/destruction.md — § 23(4).
func TestProvenProgramsCarryNoHiddenRuntime(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for _, name := range []string{"place_assignment", "slice_branches", "statics", "conditional_ownership", "generic_owned_unions", "borrowed_union_fields"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if found := llvmHiddenRuntime.FindString(llvmOf(t, name)); found != "" {
				t.Errorf("LLVM IR contains %q", found)
			}
		})
	}
}

// Ownership that every path into a merge settles the same way needs no hidden
// availability flag, also when an explicit discard makes the paths agree. Only
// a merge of an owned and a moved path keeps one.
// Rules: rules/memory/destruction.md — §§ 11.1(3), 11.2, 13.3(4), 35.4(3);
// rules/memory/copy_move.md — § 24(5).
func TestOwnershipFlagsOnlyWherePathsDisagree(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	functions := regexp.MustCompile(`(?ms)^define .*?^}`).FindAllString(llvmOf(t, "conditional_ownership"), -1)
	// Source order: free, Take, Converged, Returned, Both, main.
	want := []int{0, 0, 0, 0, 1, 0}
	if len(functions) < len(want) {
		t.Fatalf("%d functions emitted, want at least %d", len(functions), len(want))
	}
	for index, flags := range want {
		if got := strings.Count(functions[index], "alloca i1"); got != flags {
			t.Errorf("function %d has %d availability flags, want %d:\n%s", index, got, flags, functions[index])
		}
	}
}
