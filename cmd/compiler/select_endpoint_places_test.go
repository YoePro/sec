package main

import (
	"strings"
	"testing"
)

// TestSelectEndpointPlacesCLI accepts independent projected receivers and
// keeps the existing named native-type boundary and duplicate capability error.
// Rules: rules/concurrency/select.md — §§18,41,54–56;
// rules/compiler/compiler_pipeline.md — §§33–34.
func TestSelectEndpointPlacesCLI(t *testing.T) {
	const root = "../../testdata/sema/select_endpoints/"
	if _, output, code := runCLIForDiagnostics(t, "check", root+"valid.sec"); code != 0 {
		t.Fatal(code, output)
	}
	stdout, output, code := runCLIForDiagnostics(t, "emit-ir", root+"valid.sec", "-o", "-")
	if code != 4 || stdout != "" || !strings.Contains(output, "unsupported-lowering") || !strings.Contains(output, "Receiver") {
		t.Fatal(code, stdout, output)
	}
	_, output, code = runCLIForDiagnostics(t, "check", root+"conflict_invalid.sec", "--diagnostic-format=json")
	doc := decodeOccurrenceDocument(t, output)
	if code != 3 || doc.Summary.Errors != 1 || len(doc.Occurrences) != 1 || !strings.Contains(doc.Occurrences[0].Message.Text, "used by more than one branch") || len(doc.Occurrences[0].Related) != 1 {
		t.Fatal(code, output)
	}
}
