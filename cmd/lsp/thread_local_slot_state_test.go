package main

import (
	"os"
	"testing"
)

// TestThreadLocalSlotStateLSP projects canonical rejection of the obsolete slot
// operations, without inventing a parallel initialized/uninitialized model.
// Rules: rules/concurrency/thread_local.md — §§5,6,59(2); rules/tooling/lsp.md — diagnostics.
func TestThreadLocalSlotStateLSP(t *testing.T) {
	for _, tc := range []struct {
		file   string
		errors int
	}{
		{"thread_local_slot_state_valid.sec", 0},
		{"thread_local_slot_state_invalid.sec", 5},
	} {
		data, err := os.ReadFile("../../testdata/sema/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, d := range analyze("file:///tls-slot-state/main.sec", string(data)) {
			if d.Severity == 1 {
				count++
			}
		}
		if count != tc.errors {
			t.Fatalf("%s: %d errors, want %d", tc.file, count, tc.errors)
		}
	}
}
