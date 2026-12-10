package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestNoBlockRepresentedWaitFamilies checks the actual operation producers,
// reference receivers, transitive calls and conditional select preparation.
// Ordinary same-spelled methods do not become waiting intrinsics by name.
// Rules: rules/foundations/attributes.md — §§64–67;
// rules/concurrency/blocking.md — §§3,5–8,11,14;
// rules/concurrency/select.md — §§40–42,54;
// rules/concurrency/mutex.md — §§11–12,20–24.
func TestNoBlockRepresentedWaitFamilies(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/noblock_wait_families_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
	waits := map[string]string{
		"BorrowedSend": "Sender.Send", "MutableSend": "Sender.SendRevocable",
		"BorrowedReceive": "Receiver.Receive", "MutableReceive": "Receiver.Receive",
		"ThreadJoin": "Thread.join", "TaskJoin": "Task.join",
		"ObserverWait": "ProcessObserver.Wait", "ContextLock": "Mutex.Lock",
		"TimedLock": "Mutex.Lock", "TimerWait": "select without default",
		"SelectedBody": "ProcessObserver.Wait", "ForeignSleep": "",
	}
	violations := map[string]int{}
	for _, diagnostic := range errors {
		if diagnostic.ID != diagnostics.NoBlockViolation {
			t.Errorf("unexpected diagnostic: %+v", diagnostic)
			continue
		}
		name := strings.Fields(strings.TrimPrefix(diagnostic.Message, "function "))[0]
		if _, expected := waits[name]; !expected {
			t.Errorf("unexpected noBlock violation: %+v", diagnostic)
		}
		violations[name]++
		if diagnostic.Help == "" || diagnostic.Line <= 0 || diagnostic.PreviousLine <= 0 {
			t.Errorf("incomplete diagnostic: %+v", diagnostic)
		}
	}
	graph := a.CallGraph()
	for name, operation := range waits {
		if violations[name] != 1 {
			t.Errorf("%s: expected one violation, got %d", name, violations[name])
		}
		id := callGraphNodeIDByName(t, graph, name)
		summary := graph.BlockSummary(id)
		if !summary.MayBlock || len(summary.BlockPath) == 0 {
			t.Fatalf("%s has no blocking path: %+v", name, summary)
		}
		end := graph.BlockSummary(summary.BlockPath[len(summary.BlockPath)-1])
		if len(end.DirectEffects) != 1 || end.DirectEffects[0].Operation != operation {
			t.Fatalf("%s effect: %+v, want %q", name, end, operation)
		}
		if name == "SelectedBody" && len(summary.BlockPath) != 2 {
			t.Errorf("selected branch body lost its synchronous call path: %+v", summary)
		}
		if name == "ForeignSleep" && end.DirectEffects[0].Kind != BlockEffectForeign {
			t.Errorf("foreign wait must remain unknown: %+v", end)
		}
	}
	for _, name := range []string{"BorrowedPoll", "ProbeLock", "ReadySelect", "OrdinaryNames"} {
		summary := graph.BlockSummary(callGraphNodeIDByName(t, graph, name))
		if summary.MayBlock || len(summary.DirectEffects) != 0 {
			t.Errorf("%s unexpectedly blocks: %+v", name, summary)
		}
	}
}
