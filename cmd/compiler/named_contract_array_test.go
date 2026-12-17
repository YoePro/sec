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

// Runtime conversions into constrained named fixed arrays run natively: the
// extent decides every length and notEmpty contract, so Some3(v) is an
// unchecked conversion, while unique compares every pair of direct elements
// (integers and floats) and reports ContractKind.Unique with its declaration
// index under try, or traps with ContractFailure without try.
// Rules: rules/types/contracts.md — §§ 9(4), 9(6)-(8), 12, 13.1.
func TestNamedFixedArrayContractConversion(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	fixture := "../../testdata/build/native/named_contract_array.sec"
	ir, stderr, code := runCLIForDiagnostics(t, "emit-ir", fixture, "-o", "-")
	if code != 0 {
		t.Fatalf("emit-ir: %d %s", code, stderr)
	}
	start := strings.Index(ir, `func "main::Classify(int[4])"`)
	if start < 0 {
		t.Fatalf("missing Classify:\n%s", ir)
	}
	body := ir[start:]
	body = body[:strings.Index(body, "\n  }")]
	for _, want := range []string{"array.extract", "int.compare eq", "Kind=", "contract.check", "named.construct-validated"} {
		if !strings.Contains(body, want) {
			t.Fatalf("Classify misses %q:\n%s", want, body)
		}
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, fixture); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("status = %v, want 42 (another status names the failing case)", err)
	}
	source, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	violating := filepath.Join(t.TempDir(), "violating.sec")
	if err := os.WriteFile(violating, []byte(strings.Replace(string(source), "Panics(distinct)", "Panics(first)", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runNativeProgram(t, violating); !errors.As(err, &exit) || exit.Exited() {
		t.Fatalf("duplicate without try did not trap: %v", err)
	}
}
