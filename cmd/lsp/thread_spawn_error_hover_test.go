package main

import (
	"os"
	"strings"
	"testing"
)

// TestThreadSpawnTLSInfrastructureTooling presents the same canonical boundary
// for builtin enum/type hover and selector completion, without confusing an
// unrelated same-spelled field or a different creation failure with TLS setup.
// Rules: rules/concurrency/thread_local.md — §38(1–5);
// rules/concurrency/threads.md — §§19(1),51(3–5); rules/tooling/lsp.md — "Hover", "Completion".
func TestThreadSpawnTLSInfrastructureTooling(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/thread_spawn_tls_infrastructure.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	const uri = "file:///thread-spawn-infrastructure/main.sec"
	for _, d := range analyze(uri, source) {
		if d.Severity == 1 {
			t.Fatal(d)
		}
	}
	for _, offset := range []int{
		strings.Index(source, "ThreadSpawnError"),
		strings.Index(source, ".ThreadLocalInitializationFailed") + 1,
	} {
		hover, ok := hoverForSource(uri, source, offsetPosition(source, offset))
		if !ok {
			t.Fatal("missing hover", offset)
		}
		for _, want := range []string{"TLS infrastructure", "does not represent", "remain lazy"} {
			if !strings.Contains(hover.Contents.Value, want) {
				t.Fatal(want, hover)
			}
		}
	}
	for _, needle := range []string{".OutOfMemory", "value.ThreadLocalInitializationFailed"} {
		offset := strings.Index(source, needle) + strings.Index(needle, ".") + 1
		hover, _ := hoverForSource(uri, source, offsetPosition(source, offset))
		if strings.Contains(hover.Contents.Value, "TLS infrastructure") {
			t.Fatal("unrelated hover", hover)
		}
	}
	for _, offset := range []int{
		strings.Index(source, "ThreadSpawnError.") + len("ThreadSpawnError."),
		strings.Index(source, "_ =>"),
	} {
		found := false
		for _, item := range completeSource(uri, source, offset) {
			if item.Label == "ThreadLocalInitializationFailed" || item.Label == "ThreadSpawnError.ThreadLocalInitializationFailed" {
				found = true
				if !strings.Contains(item.Documentation, "TLS infrastructure") || !strings.Contains(item.Documentation, "does not represent") {
					t.Fatal(item)
				}
			} else if strings.Contains(item.Documentation, "TLS infrastructure") {
				t.Fatal("unrelated completion", item)
			}
		}
		if !found {
			t.Fatal("missing TLS infrastructure variant at", offset)
		}
	}
}
