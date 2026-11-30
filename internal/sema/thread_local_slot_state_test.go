package sema

import (
	"os"
	"strings"
	"testing"
)

// TestThreadLocalSlotState rejects the legacy ways to empty or reinitialize a
// TLS slot and permits repeated canonical observations/exchanges of move-only T.
// Rules: rules/concurrency/thread_local.md — §§5,6(1–4),17,59(2).
func TestThreadLocalSlotState(t *testing.T) {
	for _, tc := range []struct {
		file string
		want []string
	}{
		{"thread_local_slot_state_valid.sec", nil},
		{"thread_local_slot_state_invalid.sec", []string{"unknown member Value", "unknown member value", "unknown function or type local.Take", "unknown member Value", "unknown member Value"}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile("../../testdata/sema/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			errors := analyzeSourceRaw(t, string(data))
			if len(errors) != len(tc.want) {
				t.Fatalf("errors = %v, want %v", errors, tc.want)
			}
			for i, want := range tc.want {
				if !strings.Contains(errors[i].Message, want) {
					t.Fatalf("error %d = %v, want %s", i, errors[i], want)
				}
			}
		})
	}
}
