package main

import (
	"strings"
	"testing"
)

// Mandatory callable parameter checks run in the real compiler before IR;
// function values never erase forced transfer or native variadic shape.
// Rules: rules/declarations/lambda-functions.md — §§4,7,11,30.
func TestCallableParameterContractsCLI(t *testing.T) {
	_, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/callable_parameter_contracts/valid", "--diagnostic-format=json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", "../../testdata/sema/callable_parameter_contracts/invalid/main.sec", "--diagnostic-format=json", "-o", "-")
	if code != 3 || stdout != "" {
		t.Fatal(code, stdout, stderr)
	}
	messages := ""
	for _, d := range decodeOccurrenceDocument(t, stderr).Occurrences {
		messages += d.Message.Text + "\n"
		if d.ID != nil && *d.ID == "S1007" && (len(d.Related) == 0 || d.Related[0].Span.Start.Line != 3) {
			t.Fatal("indirect ownership contract points away from declaration", d)
		}
	}
	for _, want := range []string{"explicit <- ownership transfer", "consumed by call", "fn(-> int)", "fn(...int)", "borrowed parameter"} {
		if !strings.Contains(messages, want) {
			t.Fatal(want, stderr)
		}
	}
}
