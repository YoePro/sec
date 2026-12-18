package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// P24-46 (package24 §§ 35(4), 36-37, 39; struct.md § 15A; layout.md
// § 47.5): MD-019 pack/byteOffset/minAlign structs reach the native track
// only with the schema-20 layout table. Their records carry the resolver's
// explicit placement, marked placement = "explicit"; the native lowering
// realizes it with explicit padding, also nested in a natural struct and in a
// fixed array, and the program runs. Without the table the emitter refuses
// instead of lowering natural placement.
// Rules: rules/declarations/struct.md — § 15A;
// rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 35(4), 36-37, 39.
func TestExplicitLayoutStructsRunAtSchema20(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	source := "../../testdata/codegen/explicit_layout/packed.sec"
	t.Setenv("SEC_TEST_DIALECT_SCHEMA", "19")
	if _, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-"); code == 0 || !strings.Contains(stderr, "explicit layout modifiers") {
		t.Fatalf("schema 19 accepted an explicit layout struct: %d %s", code, stderr)
	}
	t.Setenv("SEC_TEST_DIALECT_SCHEMA", "20")
	text, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-")
	if code != 0 {
		t.Fatalf("emit-sec-mlir at schema 20: %d %s", code, stderr)
	}
	for _, want := range []string{
		`field_offsets = [0 : i64, 1 : i64, 5 : i64], field_sizes = [1 : i64, 4 : i64, 2 : i64], kind = "struct", placement = "explicit"`,
		`field_offsets = [0 : i64, 8 : i64, 12 : i64], field_sizes = [1 : i64, 4 : i64, 2 : i64], kind = "struct", placement = "explicit"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("schema-20 output lacks %s", want)
		}
	}
	verify := exec.Command(tool, "-", "--sec-verify-resolved-layouts", "-o", os.DevNull)
	verify.Stdin = strings.NewReader(text)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("resolved-layout verification: %v\n%s", err, result)
	}
	if err := runNativeProgram(t, source); err != nil {
		t.Fatalf("schema-20 status = %v, want 0", err)
	}
}
