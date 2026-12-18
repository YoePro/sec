package main

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// P23-25..28 (package23 §§ 34, 36; dialect v19 §§ 1, 14): at the explicit
// schema 19 every native P23 string program emits the module marker, keeps
// the phase-A sec.string operations (admitted early like the v17 decimals),
// passes --sec-verify-strings and --sec-verify-string-materialization with
// the other verifiers of the single track, and runs with the same status as
// the default schema.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 34, 36;
// rules/mlir/dialect-versions/sec_mlir_dialect_v19.md — §§ 1, 14.
func TestStringsRunAtSchema19(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	t.Setenv("SEC_TEST_DIALECT_SCHEMA", "19")
	stringOps := false
	for _, test := range []struct {
		fixture string
		status  int
	}{
		{"string_values", 0}, {"string_search", 0}, {"string_positions", 0},
		{"named_strings", 0}, {"string_aggregates", 0}, {"string_size_observations", 42},
	} {
		source := "../../testdata/build/native/" + test.fixture + ".sec"
		text, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-")
		if code != 0 || !strings.Contains(text, "sec.dialect_version = 19 : i32") {
			t.Fatalf("%s: emit-sec-mlir at schema 19: %d %s", test.fixture, code, stderr)
		}
		stringOps = stringOps || strings.Contains(text, `"sec.string.`)
		err := runNativeProgram(t, source)
		var exit *exec.ExitError
		switch {
		case test.status == 0 && err != nil:
			t.Fatalf("%s: schema-19 status = %v, want 0", test.fixture, err)
		case test.status != 0 && (!errors.As(err, &exit) || exit.ExitCode() != test.status):
			t.Fatalf("%s: schema-19 status = %v, want %d", test.fixture, err, test.status)
		}
	}
	if !stringOps {
		t.Fatal("no fixture emitted a sec.string operation")
	}
}
