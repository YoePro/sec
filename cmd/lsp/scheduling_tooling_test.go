package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Scheduling tooling keeps logical task operations distinct from physical
// thread hints, navigates canonical configuration declarations and refreshes
// mandatory execution-context diagnostics when an offered completion is used.
// Rules: rules/concurrency/scheduling.md §§55-57;
// rules/concurrency/threads.md §§6-7,10;
// rules/tooling/lsp.md — Hover, Completion, Navigation and references.
func TestSchedulingTooling(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	data, err := os.ReadFile("../../testdata/lsp/scheduling_tooling.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, d := range analyze(uri, source) {
		if d.Severity == 1 {
			t.Fatal("valid scheduling source", d)
		}
	}
	for _, owner := range []string{"Task", "Thread"} {
		offset := strings.Index(source, owner+".Yield") + len(owner) + 1
		pos := offsetPosition(source, offset+1)
		hover, ok := hoverForSource(uri, source, pos)
		if !ok || !strings.Contains(hover.Contents.Value, "static fn Yield() void") || !strings.Contains(hover.Contents.Value, "synchronization edge") {
			t.Fatal(owner, "incomplete yield hover", hover)
		}
		wants := []string{"scheduler hint", "Not a cancellation point"}
		if owner == "Task" {
			wants = []string{"logical task", "cancellation point", "ordinary main has none"}
		}
		for _, want := range wants {
			if !strings.Contains(hover.Contents.Value, want) {
				t.Fatal(owner, "missing hover distinction", want, hover)
			}
		}
		assertCompletionLabels(t, completeSource(uri, source, offset), []string{"Yield"})
		locations := definitionsForSource(uri, source, pos)
		if len(locations) != 1 {
			t.Fatal(owner, "missing yield navigation", locations)
		}
		definition, ok := compilerKnownDefinitionText(locations[0].URI)
		if !ok || !strings.Contains(definition, "static fn Yield() void") || !strings.Contains(definition, "rules/concurrency/scheduling.md") {
			t.Fatal(owner, "wrong yield definition", definition)
		}
	}
	for _, name := range []string{"ThreadConfig", "ThreadPriority", "CpuSet", "ThreadStartMode", "ThreadSetting", "ThreadStorage"} {
		pos := offsetPosition(source, strings.Index(source, name)+1)
		locations := definitionsForSource(uri, source, pos)
		if len(locations) != 1 || locations[0].URI == uri || strings.HasPrefix(locations[0].URI, compilerKnownScheme+":") {
			t.Fatal(name, "must navigate to canonical source declaration", locations)
		}
		definition, err := os.ReadFile(pathFromURI(locations[0].URI))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(definition), "\n")
		line := locations[0].Range.Start.Line
		if line < 0 || line >= len(lines) || !strings.Contains(lines[line], name) {
			t.Fatal(name, "wrong source declaration position", locations)
		}
	}
	// Context-independent completion is permitted only with a precise error
	// on use. Test the actual offered Yield at an ordinary entry point.
	invalid := strings.Replace(source, "Thread.Yield()", "Task.Yield()", 1)
	assertCompletionLabels(t, completeSource(uri, invalid, strings.LastIndex(invalid, "Task.Yield")+len("Task.")), []string{"Yield"})
	for _, current := range []string{invalid, source, invalid, source} {
		count := 0
		for _, d := range analyze(uri, current) {
			if d.Severity != 1 {
				continue
			}
			count++
			if current == source || d.Code != "S1213" || d.Range.Start.Line != 7 || !strings.Contains(d.Message, "ordinary program entry is not a logical task") {
				t.Fatal("imprecise/stale execution-context diagnostic", d)
			}
		}
		if current == invalid && count != 1 {
			t.Fatal("missing context diagnostic on selected completion", count)
		}
	}
}
