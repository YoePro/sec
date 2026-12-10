package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"testing"
)

// TestResolvedStatementFlowLSP preserves Sema's nested-select/match flow in
// unsaved edits, including repair and reuse of the same document URI.
// Rules: rules/control-flow/flowcontrol_match.md — §23;
// rules/tooling/lsp.md — "Shared diagnostic model".
func TestResolvedStatementFlowLSP(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, name := range []string{"valid", "unreachable_invalid", "valid"} {
		data, err := os.ReadFile("../../testdata/control_flow/statement_flow/" + name + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		errors := 0
		for _, diagnostic := range analyze(uri, string(data)) {
			if diagnostic.Severity != 1 {
				continue
			}
			errors++
			if name == "valid" || diagnostic.Code != diagnostics.UnreachableStatement || diagnostic.Range.Start.Line == 0 {
				t.Fatal(name, diagnostic)
			}
		}
		if name == "unreachable_invalid" && errors != 1 {
			t.Fatalf("errors=%d", errors)
		}
	}
}
