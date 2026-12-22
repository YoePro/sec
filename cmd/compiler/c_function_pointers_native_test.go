package main

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// Each target calls through a C function pointer with the C signature's own
// transport, and passes the address of a private bridge as callback.
// Rules: rules/platform/ffi.md — §§ 24–26; rules/platform/abi.md — §§ 22–24;
// rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 19–21.
func TestCFunctionPointersPerTarget(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	source := "../../testdata/build/native/foreign_callbacks.sec"
	for target, size := range map[string]string{"linux-amd64": "i64", "linux-arm64": "i64", "darwin-arm64": "i64", "linux-armv7": "i32"} {
		t.Run(target, func(t *testing.T) {
			text, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "--target", target, "-o", "-")
			if code != 0 {
				t.Fatalf("emit-llvm: %d %s", code, stderr)
			}
			bridge := regexp.MustCompile(`call void @qsort\(ptr %\d+, ` + size + ` 4, ` + size + ` 4, ptr (@\w+)\)`).FindStringSubmatch(text)
			if bridge == nil {
				t.Fatal("qsort does not get the address of a callback bridge")
			}
			for _, pattern := range []string{
				`define internal i32 ` + bridge[1] + `\(ptr %0, ptr %1\)`,
				`call i32 %\d+\(i32 %\d+\)`,
				`call i32 \(ptr, ` + size + `, ptr, \.\.\.\) %\d+\(ptr %\d+, ` + size + ` 64, ptr %\d+, i32 -7, double 1\.5\d*e\+00\)`,
			} {
				if !regexp.MustCompile(pattern).MatchString(text) {
					t.Errorf("%s lacks %s", target, pattern)
				}
			}
		})
	}
}

// A callback may adapt a function of another module; its bridge stays local
// to the module that makes it.
// Rules: rules/platform/ffi.md — § 25; rules/platform/abi.md — §§ 23, 31.
func TestCCallbackOfAnotherModule(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := t.TempDir()
	writeModuleFiles(t, dir, map[string]string{
		".sec/sec.toml": projectMoveManifest,
		"handlers/handlers.sec": "module handlers\n\ntype Handler c::fn(c::int) c::int\n\nfn Double(value: c::int) c::int {\n    return value * 2\n}\n\nfn Make() Handler {\n    return c::callback(Double)\n}\n\n" +
			"fn Run(handler: Handler, value: c::int) c::int {\n    unsafe {\n        if handler is null {\n            return 0\n        }\n        return handler(value)\n    }\n}\n",
		"main.sec": "module main\n\nimport \"handlers\"\n\nfn main() int {\n    if handlers.Run(handlers.Make(), 4) != 8 {\n        return 1\n    }\n" +
			"    if handlers.Run(c::callback(handlers.Double), -3) != -6 {\n        return 2\n    }\n    return 0\n}\n",
	})
	program := filepath.Join(dir, "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", filepath.Join(dir, "main.sec"), "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	if output, err := exec.Command(program).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, output)
	}
}

// A function of an imported module, and one named inside its own module, are
// function values; a method name and an unsafe function stay errors.
// Rules: rules/declarations/functions.md — Function values.
func TestFunctionValueOfAnotherModule(t *testing.T) {
	const tail = "\n    return int(chosen(2))\n}\n"
	for name, test := range map[string]struct{ value, want string }{
		"imported":  {"handlers.Double", ""},
		"undefined": {"handlers.Missing", "undefined variable handlers"},
		"unsafe":    {"handlers.Raw", "unsafe function Raw cannot be used as a function value"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeModuleFiles(t, dir, map[string]string{
				".sec/sec.toml": projectMoveManifest,
				"handlers/handlers.sec": "module handlers\n\nfn Double(value: int32) int32 {\n    return value * 2\n}\n\nunsafe fn Raw(value: int32) int32 {\n    return value\n}\n\n" +
					"fn Own() fn(int32) int32 {\n    return Double\n}\n",
				"main.sec": "module main\n\nimport \"handlers\"\n\nfn main() int {\n    let chosen: fn(int32) int32 := " + test.value + tail,
			})
			out, stderr, code := runCLIForDiagnostics(t, "check", filepath.Join(dir, "main.sec"))
			if text := out + stderr; (code == 0) != (test.want == "") || !strings.Contains(text, test.want) {
				t.Fatalf("check: %d %s", code, text)
			}
		})
	}
}
