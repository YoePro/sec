package main

import (
	"encoding/json"
	"sec/internal/diagnostics"
	"sec/internal/parser"
	"sec/internal/sema"
	"testing"
)

// TestDiagnosticClassesLSP carries the same registered class as the CLI without
// changing proof, severity, code, locations or semantic arguments through JSON.
// Rules: rules/compiler/compiler.md §§73,80–81; rules/tooling/diagnostics.md §§8,16.
func TestDiagnosticClassesLSP(t *testing.T) {
	for _, id := range []string{diagnostics.ConfigurationStackInvalidTable, diagnostics.UseAfterDiscard, diagnostics.AtomicCapabilityUnverified,
		diagnostics.CompilerCapabilityUnavailable, diagnostics.LinkToolchainInvocation, diagnostics.LinkResolution, diagnostics.CompileTimeCompilerInvariantFailure, diagnostics.CompileTimeResourceLimit, "unmigrated", ""} {
		for _, proof := range []diagnostics.ProofState{"", diagnostics.ProofUnproven, diagnostics.ProofInvalid} {
			e := sema.Error{ID: id, Message: "type error unsupported toolchain ICE", Line: 1, Column: 2, EndLine: 1, EndColumn: 3, ProofState: proof, Arguments: map[string]string{"identifier": "Ω"}}
			d := semaDiagnostic(e, 1, "xΩ")
			b, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			var got diagnostic
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			if got.Data.Class != diagnostics.Classify(id) || got.Data.ProofState != proof || got.Data.Arguments["identifier"] != "Ω" || got.Code != id || got.Range != d.Range || got.Message != e.DisplayMessage() {
				t.Fatal(got)
			}
		}
	}
	d := structuredParserDiagnostic(parser.Diagnostic{ID: diagnostics.ParserSyntaxError, Message: "internal compiler error"}, "")
	if d.Data.Class != diagnostics.ClassSource {
		t.Fatal("parsed prose as ownership", d)
	}
}
