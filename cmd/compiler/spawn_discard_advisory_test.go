package main

import (
	"strings"
	"testing"
)

// CLI JSON and human diagnostics never advise on ignored final calls in
// otherwise valid void spawn blocks. Child typing stays with the spawn producer.
// Rules: rules/tooling/diagnostics.md §25(8); rules/concurrency/spawn.md §3A(8).
func TestSpawnDiscardAdvisoryCLI(t *testing.T) {
	file := "../../testdata/sema/spawn_blocks/advice.sec"
	_, output, code := runCLIForDiagnostics(t, "check", file, "--diagnostic-format=json")
	if code != 0 {
		t.Fatal(code, output)
	}
	doc := decodeOccurrenceDocument(t, output)
	if len(doc.Occurrences) != 0 {
		t.Fatal(output)
	}
	_, human, code := runCLIForDiagnostics(t, "check", file)
	if code != 0 || strings.Contains(human, "successful handle is") || strings.Contains(human, "A3001") {
		t.Fatal(code, human)
	}
}
