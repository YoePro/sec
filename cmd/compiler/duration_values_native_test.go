package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// Duration values reach Semantic IR, the Sec dialect and native code as the
// core struct holding their int64 nanoseconds. A constant conversion (a
// contextual quantity literal or explicit duration(q)) materializes
// struct.construct of Sema's exact nanosecond value; durations pass and
// return by trivial copy; the six comparisons read both nanosecond fields and
// compare them signed; a property such as Seconds calls the core getter.
// Native execution covers comparisons inside one function (struct values
// fold before the LLVM track's entry gate).
// Rules: rules/types/temporal.md — §§ 5, 5.5; rules/compiler/semantic_ir.md — § 58.
func TestDurationValuesLowerAndCompareNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	dir := t.TempDir()
	lowered := filepath.Join(dir, "lowered.sec")
	if err := os.WriteFile(lowered, []byte(`module main

fn Pass(d: duration) duration {
    return d
}

fn Compare(a: duration, b: duration) bool {
    return a == b || a != b && a < b && a <= b && a > b && a >= b
}

fn Seconds(a: duration) int64 {
    return a.Seconds
}

fn main() int {
    let a: duration := 2<s>
    let b := duration(1500<ms>)
    if Compare(b, Pass(a)) {
        return 1
    }
    return 0
}
`), 0644); err != nil {
		t.Fatal(err)
	}
	ir, stderr, code := runCLIForDiagnostics(t, "emit-ir", lowered, "-o", "-")
	if code != 0 {
		t.Fatalf("emit-ir: %d %s", code, stderr)
	}
	for _, want := range []string{
		`struct "core::duration"`, "const.int 2000000000", "const.int 1500000000", "struct.construct #0=",
		"int.compare eq", "int.compare ne", "int.compare lt", "int.compare le", "int.compare gt", "int.compare ge",
		`call.direct "main::Pass(core::duration)"`, `"core::duration.Seconds.get()"`,
	} {
		if !strings.Contains(ir, want) {
			t.Fatalf("missing %q in:\n%s", want, ir)
		}
	}
	if got := strings.Count(ir, "struct.extract-field"); got != 12 {
		t.Fatalf("want two nanosecond reads per comparison (12), got %d:\n%s", got, ir)
	}
	if mlir, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", lowered, "-o", "-"); code != 0 || !strings.Contains(mlir, `"sec.int.cmp"`) {
		t.Fatalf("emit-sec-mlir: %d %s\n%s", code, stderr, mlir)
	}

	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	native := filepath.Join(dir, "native.sec")
	if err := os.WriteFile(native, []byte(`module main

fn main() int {
    let a: duration := 2<s>
    let b := duration(1500<ms>)
    let c := duration(2000<ms>)
    if !(b < a) {
        return 1
    }
    if a != c {
        return 2
    }
    if a > c || b >= a || !(a <= c) {
        return 3
    }
    return 7
}
`), 0644); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, native); !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("status = %v, want 7", err)
	}
}
