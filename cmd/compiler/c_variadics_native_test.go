package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// Each target gets one variadic declaration and calls whose extra arguments
// are the promoted C types; LLVM applies the target's own variadic rules to
// them. The compiler's float formatting shares the symbol.
// Rules: rules/platform/ffi.md — §§ 26–27; rules/platform/abi.md — § 24;
// rules/mlir/packages/sec-mlir-dialect_package25.md — § 22.
func TestCVariadicCallsPerTarget(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	source := "../../testdata/build/native/foreign_variadics.sec"
	for target, size := range map[string]string{"linux-amd64": "i64", "linux-arm64": "i64", "darwin-arm64": "i64", "linux-armv7": "i32"} {
		t.Run(target, func(t *testing.T) {
			text, stderr, code := runCLIWithTestHeap(t, target, "emit-llvm", source, "--target", target, "-o", "-")
			if code != 0 {
				t.Fatalf("emit-llvm: %d %s", code, stderr)
			}
			if strings.Count(text, "declare i32 @snprintf(") != 1 {
				t.Errorf("want one declaration of snprintf")
			}
			for _, pattern := range []string{
				`declare i32 @snprintf\(ptr, ` + size + `, ptr, \.\.\.\)`,
				`call i32 \(ptr, ` + size + `, ptr, \.\.\.\) @snprintf\(ptr %\d+, ` + size + ` 128, ptr %\d+, i32 -7, i32 65000, double 1\.5\d*e\+00, i64 -9000000000, i32 1, ptr %\d+\)`,
				`call i32 \(ptr, ` + size + `, ptr, \.\.\.\) @snprintf\(ptr %\d+, ` + size + ` 128, ptr %\d+\)`,
			} {
				if !regexp.MustCompile(pattern).MatchString(text) {
					t.Errorf("%s lacks %s", target, pattern)
				}
			}
		})
	}
}

// A binding module's variadic declaration keeps its contract in the module
// that calls it, and each module plans its own calls.
// Rules: rules/platform/ffi.md — § 26; rules/platform/abi.md — §§ 31, 35.
func TestCVariadicDeclarationOfAnotherModule(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := t.TempDir()
	writeModuleFiles(t, dir, map[string]string{
		".sec/sec.toml": projectMoveManifest,
		"libc/libc.sec": "module libc\n\nunsafe extern \"C\" fn malloc(size: c::ulong) RawPtr[c::char]\nunsafe extern \"C\" fn snprintf(buffer: RawPtr[c::char], size: c::ulong, format: RawPtr[c::char], ...) c::int\n\n" +
			"fn Width(format: RawPtr[c::char], value: c::short) c::int {\n    unsafe {\n        return snprintf(malloc(64), 64, format, value)\n    }\n}\n",
		"main.sec": "module main\n\nimport \"libc\"\n\nfn main() int {\n    unsafe {\n        let format := libc.malloc(64)\n        format.Write(37)\n        format.Offset(1).Write(100)\n        format.Offset(2).Write(0)\n" +
			"        if libc.Width(format, -123) != 4 {\n            return 1\n        }\n        if libc.snprintf(format.Offset(8), 32, format, c::uchar(200)) != 3 {\n            return 2\n        }\n    }\n    return 0\n}\n",
	})
	program := filepath.Join(dir, "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", filepath.Join(dir, "main.sec"), "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	if output, err := exec.Command(program).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, output)
	}
}

// writeModuleFiles writes a multi-module project below dir.
// Rules: rules/declarations/modules.md — Module layout.
func writeModuleFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for path, text := range files {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
