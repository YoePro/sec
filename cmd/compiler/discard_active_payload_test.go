package main

import "testing"

// TestDiscardActivePayloadCLI shares source fixtures with Sema and the editor.
// Rules: rules/control-flow/discard.md — §§16(9),17–18;
// rules/tooling/diagnostics.md — §25.
func TestDiscardActivePayloadCLI(t *testing.T) {
	for _, kind := range []string{"valid", "invalid"} {
		_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/discard_active_payload_"+kind+".sec", "--diagnostic-format=json")
		doc := decodeOccurrenceDocument(t, output)
		wantCode, count := 0, 0
		if kind == "invalid" {
			wantCode, count = 3, 9
		}
		if code != wantCode || len(doc.Occurrences) != count {
			t.Fatal(kind, code, output)
		}
		for _, item := range doc.Occurrences {
			if item.ID == nil || *item.ID != "S1006" || item.Primary == nil || len(item.Help) == 0 {
				t.Fatal(item)
			}
		}
	}
}
