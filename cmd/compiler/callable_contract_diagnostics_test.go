package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestCallableContractDiagnosticCatalog exposes stable MD-045 C/S identities
// and the same complete explanations through JSON and human detail commands.
// It tests registry allocation, not an unimplemented contract proof producer.
// Rules: rules/tooling/diagnostics.md — §§5(16),13(4-6); MD-045 T65.
func TestCallableContractDiagnosticCatalog(t *testing.T) {
	var output bytes.Buffer
	if err := runDiagnosticCatalogCommand([]string{"--json"}, &output); err != nil {
		t.Fatal(err)
	}
	var catalog diagnosticCatalog
	if err := json.Unmarshal(output.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{
		diagnostics.CallableStackBoundExceeded,
		diagnostics.CallableStackBoundProofUnavailable,
		diagnostics.CallableStackBoundUnboundedDemand,
		diagnostics.CallableGuaranteeMismatch,
		diagnostics.CallableNoReentryProofFailed,
		diagnostics.ConfigurationAnalysisContractsInvalidMetadata,
		diagnostics.ConfigurationAnalysisContractsIncompatible,
		diagnostics.ConfigurationAnalysisTrustInvalid,
		diagnostics.ConfigurationAnalysisTrustUnresolved,
		diagnostics.ConfigurationAnalysisTrustAmbiguous,
	} {
		t.Run(id, func(t *testing.T) {
			definition, _ := diagnostics.Lookup(id)
			explanation, _ := diagnostics.Explain(id)
			found := false
			for _, entry := range catalog.Definitions {
				if entry.ID != id {
					continue
				}
				found = true
				if entry.Name != definition.Name || entry.Namespace != definition.Namespace || !entry.Mandatory || entry.DefaultSeverity != diagnostics.SeverityError || entry.Retired || entry.Explanation == nil || !reflect.DeepEqual(*entry.Explanation, explanation) {
					t.Fatalf("JSON lost canonical contract: %+v", entry)
				}
			}
			if !found {
				t.Fatal("missing registry identity in JSON catalog")
			}
			var detail bytes.Buffer
			if err := runDiagnosticCatalogCommand([]string{id}, &detail); err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{id, definition.Name, explanation.Description, explanation.Details, explanation.Example, "VALID ALTERNATIVES", "RELATED"} {
				if !strings.Contains(detail.String(), text) {
					t.Fatalf("detail lacks %q:\n%s", text, detail.String())
				}
			}
		})
	}
}
