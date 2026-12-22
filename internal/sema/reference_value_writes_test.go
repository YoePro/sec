package sema

import (
	"os"
	"testing"

	"sec/internal/diagnostics"
)

// A field, element or whole referent reached through a returned or raw-formed
// `ref T` is read-only; `ref mut T` grants the same authority as a holder.
// Rules: rules/memory/borrowing.md — §§ 7, 14.4-14.5; rules/memory/raw_pointers.md — § 18A.
func TestWritesThroughReferenceValuesFollowItsAuthority(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/shared_reference_value_write_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	_, errs := analyzeSourceWithAnalyzerRaw(t, string(data))
	if len(errs) != 6 {
		t.Fatalf("want 6 rejected writes, got %v", errs)
	}
	for _, err := range errs {
		if err.ID != diagnostics.BorrowMutableAuthority {
			t.Errorf("%v: want %s", err, diagnostics.BorrowMutableAuthority)
		}
	}
	valid, err := os.ReadFile("../../testdata/build/native/raw_references.sec")
	if err != nil {
		t.Fatal(err)
	}
	if _, errs := analyzeSourceWithAnalyzerRaw(t, string(valid)); len(errs) != 0 {
		t.Fatal(errs)
	}
}
