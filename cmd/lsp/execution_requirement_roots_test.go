package main

import (
	"os"
	"testing"

	"sec/internal/diagnostics"
)

// TestExecutionRequirementRootsLSP projects the mandatory compiler decision
// for callbacks invoked at main versus merely constructed or transported.
// Rules: rules/tooling/lsp.md — diagnostics;
// rules/concurrency/cancellation.md — §24A(6),(9); MD-138 T22–T25,T39.
func TestExecutionRequirementRootsLSP(t *testing.T) {
	for _, fixture := range []string{"valid", "invalid"} {
		data, err := os.ReadFile("../../testdata/sema/execution_requirement_roots/" + fixture + "/main.sec")
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, d := range analyze("file:///execution-roots/main.sec", string(data)) {
			if d.Severity != 1 {
				continue
			}
			count++
			if fixture == "valid" || d.Code != diagnostics.LogicalTaskContextRequired {
				t.Fatal(d)
			}
		}
		want := 0
		if fixture == "invalid" {
			want = 2
		}
		if count != want {
			t.Fatal(fixture, count, want)
		}
	}
}
