package main

import (
	"os"
	"strings"
	"testing"
)

// The editor uses the same path-sensitive join facts as compiler checking.
// Rules: rules/concurrency/tasks.md §§17,22; rules/tooling/lsp.md — Diagnostics.
func TestJoinReturningCreationHandlerLSP(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/join_returning_try_handler.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range analyze("file:///join-returning-handler/main.sec", string(source)) {
		if d.Severity == 1 {
			t.Fatal(d)
		}
	}
}

// The returned-error path must be diagnosed even when success joins the owner.
// Rules: rules/concurrency/tasks.md §§7,30; rules/tooling/lsp.md — Diagnostics.
func TestUnresolvedChildReturnLifecycleLSP(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/join_unresolved_returning_handler_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, d := range analyze("file:///join-unresolved-handler/main.sec", string(source)) {
		if d.Severity != 1 {
			continue
		}
		count++
		if d.Code != "S1280" || !strings.Contains(d.Message, "every exit path") || d.Range.End.Character <= d.Range.Start.Character {
			t.Fatal(d)
		}
	}
	if count != 1 {
		t.Fatal(count)
	}
}
