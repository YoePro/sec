package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MD-133 T41 and spawn.md § 25(5): hover on `spawn` shows the child result
// inferred from a block's explicit returns with the raw creation result and
// the successful handle. Editing the final call into an explicit return in
// the same document changes the handle from Task[void] to Task[int], removes
// the A3001 advisory and refreshes the dependent return-type diagnostic.
func TestSpawnBlockHoverFollowsReturnEdit(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	data, err := os.ReadFile("../../testdata/lsp/spawn_result_edits.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"task", "thread"} {
		t.Run(kind, func(t *testing.T) {
			uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
			owner, spawn := "Task", "spawn"
			if kind == "thread" {
				owner, spawn = "Thread", "spawn thread"
			}
			before := strings.ReplaceAll(string(data), "Task", owner)
			before = strings.Replace(before, "spawn {", spawn+" {", 1)
			after := strings.Replace(before, "{ Value() }", "{ return Value() }", 1)
			for _, step := range []struct {
				text, child, raw, handle string
				advisory, mismatch       bool
			}{
				{before, "void", "Result[" + owner + "[void], " + owner + "SpawnError]", owner + "[void]", true, true},
				{after, "int", "Result[" + owner + "[int], " + owner + "SpawnError]", owner + "[int]", false, false},
				{before, "void", "Result[" + owner + "[void], " + owner + "SpawnError]", owner + "[void]", true, true},
				{after, "int", "Result[" + owner + "[int], " + owner + "SpawnError]", owner + "[int]", false, false},
			} {
				hover, ok := hoverForSource(uri, step.text, offsetPosition(step.text, strings.Index(step.text, "spawn")+1))
				if !ok {
					t.Fatalf("no hover on spawn in %q", step.text)
				}
				for _, want := range []string{"child result: `" + step.child + "`", "creation result: `" + step.raw + "`", "successful handle: `" + step.handle + "`"} {
					if !strings.Contains(hover.Contents.Value, want) {
						t.Fatalf("hover missing %q:\n%s", want, hover.Contents.Value)
					}
				}
				advisories, mismatches, errors := 0, 0, 0
				for _, d := range analyze(uri, step.text) {
					if d.Code == "A3001" {
						advisories++
					}
					if d.Severity == 1 {
						errors++
					}
					if d.Severity == 1 && strings.Contains(d.Message, owner+"[void]") {
						mismatches++
					}
				}
				if (advisories == 1) != step.advisory || advisories > 1 || (mismatches > 0) != step.mismatch || !step.mismatch && errors != 0 {
					t.Fatalf("diagnostics for %q: advisories=%d mismatches=%d errors=%d", step.text, advisories, mismatches, errors)
				}
			}
			// Invalid inference and unsupported process creation must not retain
			// the successful child's old type in the same cached document.
			for _, invalid := range []string{
				strings.Replace(after, "return Value()", "return None", 1),
				strings.Replace(after, spawn+" {", "spawn process {", 1),
			} {
				hover, _ := hoverForSource(uri, invalid, offsetPosition(invalid, strings.Index(invalid, "spawn")+1))
				if strings.Contains(hover.Contents.Value, "successful handle:") {
					t.Fatal("stale successful spawn hover", hover)
				}
				errors := 0
				for _, d := range analyze(uri, invalid) {
					if d.Severity == 1 {
						errors++
					}
				}
				if errors == 0 {
					t.Fatal("invalid spawn accepted")
				}
			}
		})
	}
}

// A spawned call keeps the callable's declared result; hover says so.
func TestSpawnCallHoverShowsDeclaredResult(t *testing.T) {
	const uri = "file:///spawn-hover-call/main.sec"
	text := "module main\nfn Value() int { return 42 }\nfn F() Result[Thread[int], ThreadSpawnError] {\n    return spawn thread Value()\n}\n"
	hover, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, "spawn")+1))
	if !ok || !strings.Contains(hover.Contents.Value, "spawn thread call") || !strings.Contains(hover.Contents.Value, "declared by the spawned callable") ||
		!strings.Contains(hover.Contents.Value, "`Result[Thread[int], ThreadSpawnError]`") {
		t.Fatalf("hover: %v %s", ok, hover.Contents.Value)
	}
}
