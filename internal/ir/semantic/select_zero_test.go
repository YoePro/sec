package semantic

import (
	"os"
	"strings"
	"testing"
)

// TestSelectZeroProducesVerifiedIR exercises scoped execution and cleanup for
// the proved pure-zero form, including explicit source-provenance markers.
// Rules: rules/concurrency/select.md — §§31–32,35,38,44,55;
// rules/compiler/semantic_ir.md — §80(11–13); rules/memory/destruction.md — §13.
func TestSelectZeroProducesVerifiedIR(t *testing.T) {
	for _, source := range []string{
		"@noBlock\nfn Probe() void { select { after 0<selecttick> => {} } }",
		"fn Probe() int { select { after +0<selecttick> => { return 7 } } }",
		"fn Probe() int { select { after 0<selecttick> => { select { default => { return 7 } } } } }",
		"fn Probe() void { defer { select { after 0<selecttick> => { discard 0 } } } }",
	} {
		module := buildSelectDefaultModule(t, source)
		if err := Verify(module); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(Format(module), string(OpSelectZeroTimeoutCommit)) {
			t.Fatal("missing zero commit", Format(module))
		}
	}
	// An immediate marker cannot conceal a timer, effect, ownership action or
	// cancellation payload. The verifier applies the same closed no-effect rule.
	for _, op := range []Operation{
		{Kind: OpSelectZeroTimeoutCommit, Operands: []ValueID{1}},
		{Kind: OpSelectZeroTimeoutCommit, Ownership: &OwnershipFacts{}},
		{Kind: OpSelectZeroTimeoutCommit, Reason: "cancelled"},
		{Kind: OpSelectDefaultCommit},
	} {
		if err := VerifySelectZeroTimeoutCommit(op); err == nil {
			t.Fatalf("invalid commit accepted: %+v", op)
		}
	}
}

// selectDurationUnits supplies ordinary time/length unit metadata for select
// fixtures without relying on unit-name heuristics in the implementation.
// Rules: rules/concurrency/select.md — §30; rules/types/units.md — Unit metadata.
func selectDurationUnits(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/sema/select_duration/units.sec")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
