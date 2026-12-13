package main

import (
	"os/exec"
	"path/filepath"
	"sec/internal/testsupport"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestIfTryConditionDiagnosticsCLI checks that failure propagation does not
// supply truthiness for non-bool successful payloads.
// Rules: rules/control-flow/flowcontrol_if.md — §§11,27–28.
func TestIfTryConditionDiagnosticsCLI(t *testing.T) {
	_, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/control_flow/if_try/non_bool_invalid.sec", "--diagnostic-format=json")
	doc := decodeOccurrenceDocument(t, stderr)
	if code != 3 || len(doc.Occurrences) != 4 {
		t.Fatal(code, stderr)
	}
	for _, occurrence := range doc.Occurrences {
		if occurrence.ID == nil || *occurrence.ID != diagnostics.IfConditionNotBool || len(occurrence.Help) == 0 || occurrence.Primary == nil || !strings.Contains(occurrence.Message.Text, "bool") || !strings.Contains(occurrence.Message.Text, "if condition") {
			t.Fatal(occurrence)
		}
	}
}

// TestIfTryConditionsRunNatively executes propagating, recovering and negated
// if-try conditions over a scalar Result (lowering v11.33); the fixture's
// status names the first failed expectation.
// Rules: rules/control-flow/flowcontrol_if.md — §§11,27–28.
func TestIfTryConditionsRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	program := filepath.Join(t.TempDir(), "if-try")
	_, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/control_flow/if_try/valid.sec", "-o", program)
	if code != 0 {
		t.Fatal(code, stderr)
	}
	if err := exec.Command(program).Run(); err != nil {
		t.Fatalf("status: %v", err)
	}
}

// TestIfTryStringPayloadRunsNatively recovers from a Result whose error union
// carries a string payload: the hosted descriptor is a tagged payload slot
// (layout.md § 20(6); package23.md § 26).
// Rules: rules/control-flow/flowcontrol_if.md — §§11,27–28;
// rules/memory/layout.md — §§ 15, 20(6).
func TestIfTryStringPayloadRunsNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	program := filepath.Join(t.TempDir(), "if-try-string")
	_, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/control_flow/if_try/string_payload.sec", "-o", program)
	if code != 0 {
		t.Fatal(code, stderr)
	}
	if err := exec.Command(program).Run(); err != nil {
		t.Fatalf("status: %v", err)
	}
}

// TestIfTryStructPayloadRunsNatively recovers from a Result whose error union
// carries a struct payload: the struct is a literal struct of its fields in
// a tagged payload slot (layout.md §§ 13, 15).
// Rules: rules/control-flow/flowcontrol_if.md — §§11,27–28;
// rules/memory/layout.md — §§ 13, 15.
func TestIfTryStructPayloadRunsNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	program := filepath.Join(t.TempDir(), "if-try-struct")
	_, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/control_flow/if_try/struct_payload.sec", "-o", program)
	if code != 0 {
		t.Fatal(code, stderr)
	}
	if err := exec.Command(program).Run(); err != nil {
		t.Fatalf("status: %v", err)
	}
}
