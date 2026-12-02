package main

import (
	"bytes"
	"strings"
	"testing"

	"sec/internal/linking"
)

// TestDynamicBindingDiagnosticTransport keeps denied environment-owned lookup
// evidence in human/JSON linking diagnostics, without fabricated source spans.
// Rules: rules/compiler/linking.md — §§32,63-64; rules/tooling/diagnostics.md — §§8-10.
func TestDynamicBindingDiagnosticTransport(t *testing.T) {
	contract := linking.DynamicResolutionContract{ID: "lookup-contract", Environment: "fixture-environment", Mode: linking.DynamicImport, Provider: "lookup-route", Kind: linking.SymbolInterposition, Model: "fixture-symbol-model", Origin: "target-owned-rule", EligibleProviders: []linking.NativeProviderIdentity{"library", "external-consumer"}}
	policy, err := linking.NewSymbolResolutionPolicy(contract.Environment, linking.OutputExecutable, false, nil, contract)
	if err != nil {
		t.Fatal(err)
	}
	symbol := linking.ArchiveSymbol{ForeignProvider: contract.Provider, ForeignName: "invoke"}
	_, resolutionError := linking.ResolveArtifactSymbols(policy, linking.ArchiveSelectionRequest{Roots: []linking.ArchiveSymbol{symbol}}, []linking.DeclaredSymbolImport{{Symbol: symbol, Mode: linking.DynamicImport, Provider: contract.Provider}})
	if resolutionError == nil {
		t.Fatal("fixture unexpectedly granted import permission")
	}
	for _, format := range []diagnosticOutputFormat{diagnosticFormatHuman, diagnosticFormatJSON} {
		var output bytes.Buffer
		reporter := &diagnosticReporter{format: format, output: &output}
		reporter.pipelineError("link", resolutionError)
		reporter.finish()
		for _, evidence := range []string{"S1263", "lookup-contract", "fixture-symbol-model", "target-owned-rule", "external-consumer", "library"} {
			if !strings.Contains(output.String(), evidence) {
				t.Fatalf("%s diagnostic omitted %q: %s", format, evidence, output.String())
			}
		}
		if format == diagnosticFormatJSON {
			document := decodeOccurrenceDocument(t, output.String())
			if len(document.Occurrences) != 1 || document.Occurrences[0].ID == nil || *document.Occurrences[0].ID != "S1263" || document.Occurrences[0].Primary != nil || len(document.Occurrences[0].Help) != 1 {
				t.Fatal(output.String())
			}
		}
	}
}
