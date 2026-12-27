package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// trappingHeap defines the hosted heap symbols as entries that must never run.
const trappingHeap = `
	.text
	.globl malloc, memset
malloc:
	ud2
memset:
	pushl %edi
	movl 8(%esp), %edi
	movl 12(%esp), %eax
	movl 16(%esp), %ecx
	rep stosb
	movl 8(%esp), %eax
	popl %edi
	ret
	.globl free
free:
	ud2
`

// A program over static, automatic and caller-supplied storage runs without a
// heap: freestanding on the 32-bit plan, malloc and free trap when called.
// Rules: rules/memory/allocation.md — §§ 5, 22; rules/memory/arena.md — §§ 10(4), 10(7), 115.
func TestFixedStorageRunsWithoutHeap(t *testing.T) {
	const fixture = "../../testdata/build/native/fixed_storage.sec"
	if err := runNativeProgram(t, fixture); err != nil {
		t.Fatalf("64-bit status = %v, want 0", err)
	}
	builtins := thirtyTwoBitToolchain(t)
	heap := filepath.Join(t.TempDir(), "heap.s")
	if err := os.WriteFile(heap, []byte(trappingHeap), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runThirtyTwoBitProgram(t, builtins, fixture, heap); err != nil {
		t.Fatalf("32-bit status = %v, want 0", err)
	}
}

// A program that never allocates names no heap or formatting symbol of the C
// library, whatever its other operations need.
// Rules: rules/memory/allocation.md — §§ 22(1), 27;
// rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — § 23.
func TestProgramsNameOnlyNeededLibrarySymbols(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	library := regexp.MustCompile(`(?m)^declare [^@\n]*@(malloc|free|snprintf|strtod|strtof)\(`)
	for name, want := range map[string]string{
		"statics": "", "string_view_text": "malloc free", "string_view_members": "", "arena_from_buffer": "malloc free",
	} {
		var found []string
		for _, match := range library.FindAllStringSubmatch(llvmOf(t, name), -1) {
			found = append(found, match[1])
		}
		if got := strings.Join(found, " "); got != want {
			t.Errorf("%s declares %q, want %q", name, got, want)
		}
	}
}

// Targets without a provider accept fixed, static and caller-supplied storage
// and refuse each operation that would need one; none falls back to a heap.
// Rules: rules/memory/allocation.md — § 22(7)-(9); rules/memory/arena.md — §§ 10, 131(10)-(11);
// rules/platform/target_profiles.md — §§ 7, 41A(3).
func TestTargetsWithoutProviderUseSuppliedStorageOnly(t *testing.T) {
	refused := filepath.Join(t.TempDir(), "refused.sec")
	program := `module main

fn Default() int {
    let mut arena := Arena {}
    match arena.New[int]() {
        Ok(v) => return *v
        Err(_) => return 1
    }
}

fn Text(n: int) string {
    return "a" + n.ToString()
}

fn Growth() int {
    let mut xs: int[]
    xs.Append(4)
    return xs[0]
}

fn main() int {
    discard Text(3)
    return Default() + Growth()
}
`
	if err := os.WriteFile(refused, []byte(program), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"baremetal-cortex-m0", "baremetal-riscv32", "freertos-cortex-m4", "unknown-wasm32"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			if _, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/build/native/fixed_storage.sec", "--target", target); code != 0 {
				t.Errorf("fixed storage is refused: %d %s", code, stderr)
			}
			_, stderr, code := runCLIForDiagnostics(t, "check", refused, "--target", target)
			if code != 3 {
				t.Fatalf("status %d, want 3: %s", code, stderr)
			}
			for _, place := range []string{":5:", ":12:", ":17:"} {
				if !strings.Contains(stderr, "refused.sec"+place) {
					t.Errorf("no error at line %s of\n%s\n%s", strings.Trim(place, ":"), program, stderr)
				}
			}
		})
	}
}
