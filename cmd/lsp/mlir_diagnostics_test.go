package main

import (
	"encoding/json"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// Rules: MD-052 §10; rules/tooling/diagnostics.md §§8,10,14,16.
func TestEmbeddedMLIRDiagnosticLSP(t *testing.T) {
	const detail = "'vendor.op' invalid Ω\n  note: expected i32, got i64"
	for _, id := range []string{diagnostics.MLIRBinding, diagnostics.MLIRInvalidIR, diagnostics.MLIRCompatibility, diagnostics.MLIRTarget, diagnostics.MLIRLoweringUnavailable} {
		value := sema.MLIRDiagnostic(id, detail, diagnostics.MLIRDiagnosticContext{
			Callable: "F[Ω]", Operation: "vendor.op", Dialect: "vendor", Target: "selected-target",
		}, lexer.Token{File: "authored.sec", Line: 1, Column: 4, Lexeme: "vendor.op"})
		d := semaDiagnostic(value, 1, "Ω  vendor.op")
		encoded, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		var got diagnostic
		if err := json.Unmarshal(encoded, &got); err != nil {
			t.Fatal(err)
		}
		if got.Code != id || got.Severity != 1 || got.Message != detail || got.Data.Class != diagnostics.Classify(id) ||
			got.Data.Arguments["mlir_detail"] != detail || got.Data.Arguments["operation"] != "vendor.op" ||
			got.Data.Arguments["dialect"] != "vendor" || got.Data.Arguments["target"] != "selected-target" || got.Data.ProofState != "" {
			t.Fatal(got)
		}
		value.Arguments["mlir_detail"] = "changed"
		if d.Data.Arguments["mlir_detail"] != detail {
			t.Fatal("LSP data aliases producer arguments")
		}
	}
}
