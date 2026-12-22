package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestReferenceProfileMatrix compares the lowered references of 32-bit and
// 64-bit hosted plans, and the refusal of a plan without object emission.
// Proven references need no runtime support on any plan. A dynamic-epoch
// reference carries a 64-bit epoch on every plan.
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 10, 11, 49;
// rules/memory/reference_model.md — §§ 13, 33.
func TestReferenceProfileMatrix(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	emit := func(fixture, target string) (string, string, int) {
		return runCLIForDiagnostics(t, "emit-llvm", "../../testdata/build/native/"+fixture+".sec", "--target", target, "-o", "-")
	}
	support := regexp.MustCompile(`@(__sec_\w+|malloc|free)\b`)
	for target, index := range map[string]string{"linux-amd64": "i64", "linux-arm64": "i64", "linux-armv7": "i32"} {
		proven, stderr, code := emit("slice_branches", target)
		if code != 0 {
			t.Fatalf("%s: %d %s", target, code, stderr)
		}
		if found := support.FindString(proven); found != "" {
			t.Errorf("%s: proven references need runtime support %s", target, found)
		}
		if !strings.Contains(proven, "{ ptr, "+index+" }") {
			t.Errorf("%s: no slice descriptor {ptr, %s}", target, index)
		}
		dynamic, stderr, code := emit("arena-new/main", target)
		if code != 0 {
			t.Fatalf("%s: %d %s", target, code, stderr)
		}
		if !strings.Contains(dynamic, "insertvalue { ptr, ptr, i64 }") {
			t.Errorf("%s: a dynamic-epoch reference does not carry a 64-bit epoch", target)
		}
	}
	for _, target := range []string{"baremetal-cortex-m4", "freertos-cortex-m4"} {
		if output, stderr, code := emit("slice_branches", target); code == 0 || output != "" || !strings.Contains(stderr, "does not implement object emission for target "+target) {
			t.Errorf("%s: code %d, output %d bytes, stderr %s", target, code, len(output), stderr)
		}
	}
}

// TestInterfaceViewKeepsItsBoundary requires a borrowed interface view to stop
// at a named capability boundary: MD-108 has not chosen its representation.
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — § 27.
func TestInterfaceViewKeepsItsBoundary(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	source := filepath.Join(t.TempDir(), "view.sec")
	program := `module main

interface Sized {
    fn Area() int
}

type Square struct { side: int }

impl Square implements Sized {
    fn Area() int { return self.side * self.side }
}

fn Measure(item: ref Sized) int {
    return item.Area()
}

fn main() int {
    let square := Square { side: 3 }
    return Measure(ref square)
}
`
	if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "-o", "-")
	if code == 0 || !strings.Contains(stderr, "unsupported-lowering") || !strings.Contains(stderr, "type Sized") {
		t.Fatalf("code %d, stderr:\n%s", code, stderr)
	}
}

// TestConcurrentUseOfReferencesIsRefused requires a program that creates a
// task or thread to stop at a capability boundary. No plan selects a protocol
// for an epoch read that races with Reset, so none may lower one unprotected.
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — § 31.
func TestConcurrentUseOfReferencesIsRefused(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for name, creation := range map[string][2]string{
		"task":   {"spawn Work()", "discard await worker"},
		"thread": {"spawn thread Work()", "join worker"},
	} {
		source := filepath.Join(t.TempDir(), name+".sec")
		program := "module main\n\nfn Work() int {\n    return 1\n}\n\nfn main() int {\n    let worker := try " + creation[0] +
			" { Err(_) => { return 1 } }\n    " + creation[1] + "\n    return 0\n}\n"
		if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
			t.Fatal(err)
		}
		output, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "-o", "-")
		if code == 0 || output != "" || !strings.Contains(stderr, "unsupported-lowering") || strings.Contains(stderr, "sema error") {
			t.Errorf("%s: code %d, output %d bytes, stderr:\n%s", name, code, len(output), stderr)
		}
	}
}
