package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"sec/internal/mlir"
	"sec/internal/testsupport"
)

// TestStringConcatenationOrderRuns runs left-to-right, exactly-once segment
// evaluation of concatenation and interpolation, a fallible segment that stops
// every later one without a materialization, constant folding and mixed-width
// UTF-8 output.
// Rules: rules/foundations/operators.md — § 29.3;
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21-22, 42.
func TestStringConcatenationOrderRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/string_concat_order.sec"); err != nil {
		t.Fatalf("string_concat_order: status = %v, want 0 (another status names the failing case)", err)
	}
}

// TestStringConcatenationLengthOverflow calls the emitted materializer with
// segment lengths whose sum exceeds uint: it must report the invalid-size
// status with no data and without acquiring an Arena chunk. No source program
// can hold strings that long, so the driver is appended LLVM IR.
// Rules: rules/memory/allocation.md — § 10(7);
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 22, 40.
func TestStringConcatenationLengthOverflow(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the driver runs a linux-amd64 module")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "join.sec")
	program := "module joiner\n\nfn Join(a: string, b: string) Result[string, StringError] {\n    let text := try a + b\n    return Ok(text)\n}\n"
	if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}
	lowered := filepath.Join(dir, "join.ll")
	if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "-o", lowered, "--target", "linux-amd64"); code != 0 {
		t.Fatalf("emit-llvm: %d %s", code, stderr)
	}
	text, err := os.ReadFile(lowered)
	if err != nil {
		t.Fatal(err)
	}
	text = append(text, `
define i32 @main() {
  %state = alloca { ptr, ptr, ptr }
  store { ptr, ptr, ptr } zeroinitializer, ptr %state
  %parts = alloca [2 x { ptr, i64 }]
  store [2 x { ptr, i64 }] [{ ptr, i64 } { ptr null, i64 -1 }, { ptr, i64 } { ptr null, i64 2 }], ptr %parts
  %result = call { ptr, i64, i8 } @__sec_string_concat_try(ptr %state, ptr %parts, i64 2)
  %data = extractvalue { ptr, i64, i8 } %result, 0
  %status = extractvalue { ptr, i64, i8 } %result, 2
  %chunk = load ptr, ptr %state
  %invalid = icmp eq i8 %status, 1
  %nodata = icmp eq ptr %data, null
  %nochunk = icmp eq ptr %chunk, null
  %first = and i1 %invalid, %nodata
  %good = and i1 %first, %nochunk
  %code = select i1 %good, i32 0, i32 1
  ret i32 %code
}
`...)
	if err := os.WriteFile(lowered, text, 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "overflow")
	object := filepath.Join(dir, "overflow.o")
	if err := mlir.NewToolchain("").CompileObject(lowered, object, "x86_64-pc-linux-gnu"); err != nil {
		t.Fatalf("llc: %v", err)
	}
	if out, err := exec.Command(clang, object, "-o", binary).CombinedOutput(); err != nil {
		t.Fatalf("link: %v %s", err, out)
	}
	if err := exec.Command(binary).Run(); err != nil {
		t.Fatalf("length overflow: %v, want the invalid-size status without data or a chunk", err)
	}
}
