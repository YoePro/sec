package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestPackage18CharMaterialization lowers the canonical char-array producer
// through the P23 string value read: one sec.string.byte_at per encoded
// UTF-8 byte yields !sec.char with the byte's numeric value, appended to a
// temporary owner, and the module passes the dynamic-array, ownership and
// string verifiers on 32- and 64-bit plans.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§72–73,133;
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10-11;
// rules/compiler/compiler_known_members.md — "ToCharArray()".
func TestPackage18CharMaterialization(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	data, err := os.ReadFile("../../../testdata/semantic_ir/package18_char_materialization.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		arch  string
		width uint16
	}{{"armv7", 32}, {"amd64", 64}} {
		module, err := buildPackage18Source(t, string(data), target.arch, target.width)
		if err != nil {
			t.Fatalf("%s: %v", target.arch, err)
		}
		output, err := EmitWithOptions(module, testPlan(target.width), EmitOptions{DialectVersion: 14})
		if err != nil {
			t.Fatalf("%s: %v", target.arch, err)
		}
		if !strings.Contains(string(output), `"sec.string.byte_at"`) || !strings.Contains(string(output), "!sec.char") {
			t.Fatalf("%s: want a byte_at read yielding !sec.char:\n%s", target.arch, output)
		}
		verify := exec.Command(tool, "--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions", "--sec-verify-places",
			"--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "--sec-verify-strings", "-", "-o", os.DevNull)
		verify.Stdin = bytes.NewReader(output)
		if result, err := verify.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", target.arch, err, result)
		}
	}
}
