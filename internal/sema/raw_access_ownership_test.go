package sema

import (
	"os"
	"testing"

	"sec/internal/diagnostics"
)

// Raw access neither duplicates noncopyable owners nor overwrites a live
// destruction obligation without a specialized replacement operation.
// Rules: rules/memory/raw_pointers.md — §§11(3–5),12(2–4);
// rules/memory/copy_move.md — §§3–5,8.1.
func TestRawAccessOwnership(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/raw_access_ownership/access_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errs := analyzeSourceWithAnalyzerRaw(t, string(data))
	if len(errs) != 4 {
		t.Fatalf("expected four ownership violations, got %v", errs)
	}
	for _, node := range a.CallGraph().Nodes() {
		for _, effect := range a.CallGraph().EffectSummary(node.ID).DirectEffects {
			if effect.Kind == EffectMemoryRead || effect.Kind == EffectMemoryWrite {
				t.Fatal("rejected raw access published a successful effect", effect)
			}
		}
	}
}

// Deferred raw access contracts follow concrete substitutions through forwarding;
// successful ordinary memory accesses retain their distinct read/write effects.
// Rules: rules/memory/raw_pointers.md — §§11–12,31;
// rules/compiler/monomorphization.md — §§6–7.
func TestRawAccessGenericOwnership(t *testing.T) {
	for _, tc := range []struct {
		file   string
		errors int
	}{{"valid.sec", 0}, {"generic_invalid.sec", 3}} {
		data, err := os.ReadFile("../../testdata/sema/raw_access_ownership/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		_, errs := analyzeSourceWithAnalyzerRaw(t, string(data))
		if len(errs) != tc.errors {
			t.Fatalf("%s: expected %d errors, got %v", tc.file, tc.errors, errs)
		}
		for _, e := range errs {
			if e.PreviousLine == 0 {
				t.Fatal("specialization lost generic raw operation location", e)
			}
		}
	}
}

// A rejected write cannot commit its prepared move; an accepted write commits
// it exactly once and the reusable source is subsequently unavailable.
// Rules: rules/memory/raw_pointers.md — §12; rules/memory/copy_move.md — §8.1;
// rules/declarations/functions.md — §§17–18.
func TestRawAccessWriteTransferCommit(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/raw_access_ownership/write_transfers_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	_, errs := analyzeSourceWithAnalyzerRaw(t, string(data))
	if len(errs) != 2 || errs[0].ID != diagnostics.RawPointerInvalidOperation || errs[1].ID != diagnostics.UseAfterMove {
		t.Fatalf("wrong argument commit/rollback semantics: %v", errs)
	}
}
