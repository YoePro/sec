package main

import (
	"os"
	"strings"
	"testing"
)

// LSP transports the same mandatory metadata-only violations, including help
// and source ranges, while valid copies do not inherit payload obligations.
// Rules: rules/concurrency/threads.md §§40–43;
// rules/tooling/lsp.md — Diagnostics.
func TestThreadObserverMetadataLSP(t *testing.T) {
	for _, mode := range []string{"valid", "invalid"} {
		data, err := os.ReadFile("../../testdata/sema/thread_observer_metadata_" + mode + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, diagnostic := range analyze("file:///thread-observer-metadata/main.sec", string(data)) {
			if diagnostic.Severity != 1 {
				continue
			}
			count++
			if diagnostic.Code != "S1279" || !strings.Contains(diagnostic.Message, "ThreadObserver") || diagnostic.Range.Start.Line == 0 || !strings.Contains(diagnostic.Message, "help:") {
				t.Fatal(diagnostic)
			}
		}
		want := 0
		if mode == "invalid" {
			want = 5
		}
		if count != want {
			t.Fatal(mode, count)
		}
	}
}
