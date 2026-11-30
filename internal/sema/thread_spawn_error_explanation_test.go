package sema

import (
	"strings"
	"testing"
)

// TestThreadSpawnErrorExplanation requires nominal core identity and keeps the
// infrastructure failure separate from every other error or user member.
// Rules: rules/concurrency/thread_local.md — §38(1–5); rules/concurrency/threads.md — §51(3–5).
func TestThreadSpawnErrorExplanation(t *testing.T) {
	typ := builtinThreadLifecycleErrorType("ThreadSpawnError")
	for _, variant := range []string{"", "ThreadLocalInitializationFailed"} {
		text := ThreadSpawnErrorExplanation(typ, variant)
		for _, want := range []string{"TLS infrastructure", "does not represent", "first access", "remain lazy"} {
			if !strings.Contains(text, want) {
				t.Fatal(text, want)
			}
		}
	}
	if text := ThreadSpawnErrorExplanation(typ, "OutOfMemory"); text != "" {
		t.Fatal(text)
	}
	for _, change := range []func(*Type){
		func(t *Type) { t.Intrinsic = false },
		func(t *Type) { t.Module = "application" },
		func(t *Type) { t.Kind = StructType },
		func(t *Type) { t.Name = "ThreadAttachError" },
	} {
		other := typ
		change(&other)
		if text := ThreadSpawnErrorExplanation(other, "ThreadLocalInitializationFailed"); text != "" {
			t.Fatal(text)
		}
	}
}
