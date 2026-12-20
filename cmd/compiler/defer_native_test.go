package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestDeferRuns builds and runs defers natively: bodies run in reverse
// registration order at every function exit, including early return and
// error propagation; a defer registered in a branch is function-scoped and
// runs only when registered; the returned value is read before the defers
// run (sec-lower-cleanups; the exit status names the failing case).
// Rules: rules/control-flow/defer.md — §§ 5-15;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 39-44, 101-102.
func TestDeferRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/defer/main.sec"); err != nil {
		t.Fatalf("defer: status = %v, want 0 (another status names the failing case)", err)
	}
}

// TestDeferNativeBoundaries keeps the two forms one registration flag cannot
// represent at named capability boundaries instead of miscompiling them: a
// defer in a loop registers one instance per iteration, and a captured local
// binding is a Place without a native representation yet.
// Rules: rules/control-flow/defer.md — §§ 9, 13; rules/compiler/compiler_pipeline.md — no hidden fallback.
func TestDeferNativeBoundaries(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for name, test := range map[string]struct{ body, want string }{
		"loop":    {"fn Run() void {\n    let mut index := 0\n    while index < 3 {\n        index = index + 1\n        defer {\n            Note(1)\n        }\n    }\n}\n", "defer inside a loop"},
		"capture": {"fn Run() void {\n    let mut value := 1\n    defer {\n        Note(value)\n    }\n    value = 2\n}\n", "defer capturing a local binding"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "main.sec")
			program := "module main\n\nfn Note(id: int) void {\n    discard id\n}\n\n" + test.body + "\nfn main() int {\n    Run()\n    return 0\n}\n"
			if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
				t.Fatal(err)
			}
			_, stderr, code := runCLIForDiagnostics(t, "build", source, "-o", filepath.Join(dir, "program"))
			if code == 0 || !strings.Contains(stderr, "unsupported-lowering") || !strings.Contains(stderr, test.want) {
				t.Fatalf("code %d, stderr:\n%s", code, stderr)
			}
		})
	}
}
