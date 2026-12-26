package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// TestStringConcatenationRuns builds and runs runtime concatenation, string
// +=, a materialization larger than one Arena chunk, the try policy and rune
// and char segments (char as U+0000 + c) through the hosted implicit Arena
// (allocation.md § 28A(4); operators.md § 29.1(3); P23 §§ 19, 21-22). Where
// malloc can be interposed, a refused Arena chunk must surface as
// Err(StringError.Allocation(AllocationError.OutOfMemory)).
// Rules: rules/memory/allocation.md — § 28A(4); rules/platform/target_profiles.md — § 41A;
// rules/foundations/operators.md — § 29.1(3);
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21-22.
func TestStringConcatenationRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/string_concat/main.sec"); err != nil {
		t.Fatalf("string_concat: status = %v, want 0 (another status names the failing case)", err)
	}
	if runtime.GOOS != "linux" {
		return
	}
	program := `module main

fn join(a: string, b: string) Result[string, StringError] {
    let s := try a + b
    return Ok(s)
}

fn main() int {
    match join("x", "y") {
        Ok(_) => {
            return 1
        }
        Err(e) => {
            match e {
                StringError.Allocation(reason) => {
                    if reason == AllocationError.OutOfMemory {
                        return 0
                    }
                    return 2
                }
                _ => {
                    return 3
                }
            }
        }
    }
}
`
	if err := runWithRefusedArenaChunk(t, program); err != nil {
		t.Fatalf("refused Arena chunk: status = %v, want 0 (1 Ok, 2 other AllocationError, 3 other StringError)", err)
	}
}

// runWithRefusedArenaChunk builds program and runs it with a malloc that
// refuses every Arena chunk.
// Rules: rules/platform/target_profiles.md — § 41A(7).
func runWithRefusedArenaChunk(t *testing.T, program string) error {
	t.Helper()
	dir := t.TempDir()
	shim := filepath.Join(dir, "oom.c")
	shimSource := "#define _GNU_SOURCE\n#include <dlfcn.h>\n#include <stdlib.h>\n" +
		"void *malloc(size_t n) { static void *(*next)(size_t); if (!next) next = dlsym(RTLD_NEXT, \"malloc\");" +
		" if (n >= 65536) return NULL; return next(n); }\n"
	if err := os.WriteFile(shim, []byte(shimSource), 0o644); err != nil {
		t.Fatal(err)
	}
	library := filepath.Join(dir, "oom.so")
	if out, err := exec.Command("clang", "-shared", "-fPIC", "-o", library, shim, "-ldl").CombinedOutput(); err != nil {
		t.Skipf("malloc shim unavailable: %v %s", err, out)
	}
	source := filepath.Join(dir, "oom.sec")
	if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "oom")
	if _, stderr, code := runCLIForDiagnostics(t, "build", source, "-o", binary); code != 0 {
		t.Fatalf("build oom: %d %s", code, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run := exec.CommandContext(ctx, binary)
	run.Env = append(os.Environ(), "LD_PRELOAD="+library)
	return run.Run()
}

// TestScalarToStringRuns builds and runs the compiler-known no-argument
// ToString of bool, integers, char, float, decimal and fixed char/rune arrays
// natively: direct calls,
// interpolation holes, sized and extreme integers, shortest round-trip float
// text with its exponent and special forms, decimal R text and a ToString
// inside a concatenation. On builtin types the compiler-known member precedes
// the privileged core declaration. The explicit string(numericValue)
// conversion yields the same text as ToString for int, byte, uint, float,
// decimal and a named numeric type, with a uint len, and a named string
// materializes its text with an inner or outer try (types.md § 25.2).
// Rules: rules/compiler/compiler_known_members.md — §§ 11(4), 12(1), 52.1, 55-57, 59-61;
// rules/library/core-library.md — § 10.7; rules/types/types.md — § 25.2;
// rules/foundations/operators.md — § 29.6(6);
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21.
func TestScalarToStringRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/string_tostring/main.sec"); err != nil {
		t.Fatalf("string_tostring: status = %v, want 0 (another status names the failing case)", err)
	}
}
