package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Creation errors precede a Task owner; TaskOutcome retains normal recursive
// must-use/discard obligations after await, without flattening the callable T.
// Rules: rules/control-flow/discard.md §§15–17,23–24;
// rules/concurrency/tasks.md §§4,12,16,22.
func TestSpawnDiscardBoundary(t *testing.T) {
	for _, mode := range []string{"valid", "invalid"} {
		source, err := os.ReadFile("../../testdata/sema/spawn_discard_boundary_" + mode + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		errors := analyzeSourceRaw(t, string(source))
		if mode == "valid" {
			if len(errors) != 0 {
				t.Fatal(errors)
			}
			continue
		}
		want := map[int]string{7: diagnostics.DetachBeforeCreationHandled, 8: diagnostics.DetachBeforeCreationHandled, 9: diagnostics.NonDiscardableValue, 10: diagnostics.UnhandledMustUseResult, 11: diagnostics.UnhandledMustUseResult, 12: diagnostics.UnhandledMustUseResult, 13: diagnostics.NonDiscardableValue, 17: diagnostics.DetachBeforeCreationHandled}
		if len(errors) != len(want) {
			t.Fatal(errors)
		}
		for _, e := range errors {
			if e.ID != want[e.Line] || e.Help == "" {
				t.Fatal(e)
			}
			if e.Line == 11 && strings.Contains(e.Help, "or explicit discard") {
				t.Fatal("invalid creation discard advice", e)
			}
			if e.Line == 12 && !strings.Contains(e.Message, "TaskOutcome[Result[int, Problem]]") {
				t.Fatal("flattened outcome", e)
			}
		}
	}
}
