package semantic

import (
	"os"
	"sec/internal/sema"
	"strings"
	"testing"
)

// TestDeferredOwnershipPlansDriveStorage checks consuming captures through
// source -> Sema -> verified IR, preserving partial-owner cleanup.
// Rules: rules/control-flow/defer.md — §§9–11,24–25,30;
// rules/memory/destruction.md — §§9–12; rules/compiler/semantic_ir.md — §44.
func TestDeferredOwnershipPlansDriveStorage(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/control_flow/deferred_ownership/ir.sec")
	if err != nil {
		t.Fatal(err)
	}
	m, err := analyzedModule(t, string(data), 17)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(m); err != nil {
		t.Fatal(err)
	}
	text := Format(m)
	for _, want := range []string{"own.move-from-place", "own.discard", "cleanup.cancel", "cleanup.defer-register"} {
		if !strings.Contains(text, want) {
			t.Fatal("missing ownership operation", want, text)
		}
	}
	for _, fn := range m.Functions {
		if fn.Name != "Run" {
			continue
		}
		want := "item"
		stored := false
		for _, storage := range fn.Storages {
			stored = stored || storage.Name == want
		}
		if !stored {
			t.Fatal("consuming captured owner lacks writable storage", fn.Name)
		}
	}
}

// TestDeferredOwnershipConsumerNeedsNoSyntax prevents a return to an AST scan:
// invocation/body/binding identity, not source names or nested syntax, select
// which captured roots need writable storage. Local and foreign ends do not.
// Rules: rules/control-flow/defer.md — §§9,24,30;
// rules/compiler/semantic_ir.md — §44(2).
func TestDeferredOwnershipConsumerNeedsNoSyntax(t *testing.T) {
	plan := sema.ResolvedDeferPlan{Invocation: "parent", Body: "cleanup",
		Captures: []sema.ResolvedDeferCapture{{Binding: 1}, {Binding: 2}},
		OwnershipEnds: []sema.ResolvedOwnedCleanupCancellation{
			{Binding: 1, Invocation: "cleanup", Place: sema.Place{Projections: []sema.PlaceProjection{{Kind: sema.PlaceField, Name: "left"}}}},
			{Binding: 2, Invocation: "nested-lambda"},
			{Binding: 3, Invocation: "cleanup"},
		},
	}
	foreign := plan
	foreign.Invocation = "another-function"
	foreign.OwnershipEnds = []sema.ResolvedOwnedCleanupCancellation{{Binding: 2, Invocation: "cleanup"}}
	cleanup := sema.ResolvedCleanupPlan{Invocation: "parent", Registrations: []sema.ResolvedCleanupRegistrationSite{{Defer: &plan}, {Defer: &foreign}}}
	fb := functionBuilder{invocationPlan: &cleanup}
	fb.markDeferConsumedOwners(nil)
	if len(fb.deferConsumed) != 1 || !fb.deferConsumed[1] {
		t.Fatal("ignored canonical cancellation context", fb.deferConsumed)
	}
}
