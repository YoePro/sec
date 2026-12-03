package main

import "testing"

// Observer copying/discard and the metadata-only violations share the canonical
// compiler service and structured diagnostic registry at the CLI boundary.
// Rules: rules/concurrency/threads.md §§40–43;
// rules/tooling/diagnostics.md §14.
func TestThreadObserverMetadataCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/thread_observer_metadata_valid.sec")
	if code != 0 {
		t.Fatal(code, output)
	}
	_, output, code = runCLIForDiagnostics(t, "check", "../../testdata/sema/thread_observer_metadata_invalid.sec", "--diagnostic-format=json")
	doc := decodeOccurrenceDocument(t, output)
	if code != 3 || doc.Summary.Errors != 5 || len(doc.Occurrences) != 5 {
		t.Fatal(code, output)
	}
	for _, occurrence := range doc.Occurrences {
		if occurrence.ID == nil || *occurrence.ID != "S1279" || len(occurrence.Help) == 0 {
			t.Fatal(occurrence)
		}
	}
}
