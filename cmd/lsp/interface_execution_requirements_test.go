package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// LSP diagnostics use the same mandatory interface execution contracts as the
// CLI, including source links and help for inferred and declared mismatches.
// Changing the overlay must remove earlier errors without stale conformance.
// Rules: rules/concurrency/cancellation.md — §24A(9),§56(11);
// rules/tooling/lsp.md — Shared diagnostic model.
func TestInterfaceExecutionRequirementsLSP(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, fixture := range []string{"invalid", "valid", "invalid"} {
		source, err := os.ReadFile("../../testdata/sema/interface_execution_requirements/" + fixture + "/main.sec")
		if err != nil {
			t.Fatal(err)
		}
		conformance, roots, errors := 0, 0, 0
		for _, item := range analyze(uri, string(source)) {
			if item.Severity != 1 {
				continue
			}
			errors++
			switch item.Code {
			case diagnostics.InterfaceMemberIncompatible:
				conformance++
				if len(item.RelatedInformation) == 0 {
					t.Fatal(item)
				}
			case diagnostics.LogicalTaskContextRequired:
				roots++
			}
		}
		if fixture == "valid" {
			if errors != 0 {
				t.Fatalf("valid contracts have %d errors", errors)
			}
			text := string(source)
			for _, function := range []string{"ThroughInterface", "ThroughConstraint"} {
				start := strings.Index(text, "fn "+function)
				offset := start + strings.Index(text[start:], "value.Work(") + len("value.Work(")
				help, ok := signatureHelpForSource(uri, text, offsetPosition(text, offset))
				if !ok || len(help.Signatures) != 1 || !strings.Contains(help.Signatures[0].Label, "require(task)") {
					t.Fatalf("%s lost declared execution contract: %+v", function, help)
				}
			}
		} else if conformance != 3 || roots != 2 {
			t.Fatalf("%s: conformance=%d roots=%d errors=%d", fixture, conformance, roots, errors)
		}
	}
}
