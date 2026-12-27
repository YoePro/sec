package sema

import (
	"os"
	"strings"
	"testing"
)

// An owning T[] and an inline T[N] stay distinct in equality, copying,
// initialization, spread and the C boundary; the inline array stays a value.
// Rules: rules/collections/collections.md §§ 3, 10; rules/memory/copy_move.md § 3;
// rules/platform/ffi.md § 10; rules/declarations/spread.md § 4.1.
func TestDynamicArrayIdentityRejections(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/dynamic_array_identity_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"cannot compare ref int[] and ref int[]",
		"cannot compare int[] and int[]",
		"cannot copy move-only value values",
		"cannot copy move-only value values",
		"cannot initialize int[] with int[2]",
		"cannot initialize int[2] with int[]",
		"cannot spread int[] into fixed-arity call",
		"parameter 1 values has type int[], which cannot cross the C ABI boundary",
	}
	errors := analyzeSourceRaw(t, string(source))
	if len(errors) != len(want) {
		t.Fatalf("diagnostics: %+v", errors)
	}
	for index, text := range want {
		if !strings.Contains(errors[index].Message, text) {
			t.Errorf("diagnostic %d = %q, want %q", index, errors[index].Message, text)
		}
	}
}
