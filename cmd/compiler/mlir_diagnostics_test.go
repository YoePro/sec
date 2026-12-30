package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Rules: MD-052 §10; rules/tooling/diagnostics.md §§8,10,14.
func TestEmbeddedMLIRDiagnosticOccurrences(t *testing.T) {
	const detail = "'vendor.op' invalid Ω\n  note: expected i32, got i64"
	for _, id := range []string{diagnostics.MLIRBinding, diagnostics.MLIRInvalidIR, diagnostics.MLIRCompatibility, diagnostics.MLIRTarget, diagnostics.MLIRLoweringUnavailable} {
		value := sema.MLIRDiagnostic(id, detail, diagnostics.MLIRDiagnosticContext{
			Callable: "F[Ω]", Operation: "vendor.op", Dialect: "vendor", Target: "selected-target",
		}, lexer.Token{File: "authored.sec", Line: 3, Column: 5, Lexeme: "vendor.op"})
		var output, human bytes.Buffer
		reporter := &diagnosticReporter{format: diagnosticFormatJSON, output: &output}
		reporter.pipelineError("MLIR verification", fmt.Errorf("verifying F: %w", value))
		reporter.finish()
		document := decodeOccurrenceDocument(t, output.String())
		if document.Summary.Errors != 1 || len(document.Occurrences) != 1 {
			t.Fatal(document)
		}
		got := document.Occurrences[0]
		if got.ID == nil || *got.ID != id || got.Unregistered || got.Class != diagnostics.Classify(id) ||
			got.Message.Text != detail || got.Arguments["mlir_detail"] != detail || got.Message.Arguments["mlir_detail"] != detail ||
			got.Arguments["operation"] != "vendor.op" || got.Arguments["dialect"] != "vendor" || got.Arguments["target"] != "selected-target" ||
			got.Primary == nil || got.Primary.Span.Start.Line != 3 || got.Primary.Span.File != "authored.sec" || len(got.Notes) != 1 {
			t.Fatalf("%s: %+v", id, got)
		}
		(&diagnosticReporter{format: diagnosticFormatHuman, output: &human}).pipelineError("MLIR verification", value)
		if !strings.Contains(human.String(), detail) || !strings.Contains(human.String(), id) {
			t.Fatal(human.String())
		}
	}
}

// Rules: MD-052 §§8(3),10; rules/compiler/semantic_ir.md §131.
func TestEmbeddedMLIRBoundaryHasRegisteredOccurrence(t *testing.T) {
	p := parser.New(lexer.NewWithFile("module main\nunsafe fn Raw(a: int) int mlir { func.return %a : i64 }\nfn main() void { discard unsafe Raw(1) }\n", "authored.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := sema.NewAnalyzer()
	if failures := a.Analyze(program); len(failures) != 0 {
		t.Fatal(failures)
	}
	_, failure := semantic.Build(program, a, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 14})
	if failure == nil {
		t.Fatal("an unimplemented body was emitted")
	}
	var output bytes.Buffer
	r := &diagnosticReporter{format: diagnosticFormatJSON, output: &output}
	r.pipelineError("semantic IR", failure)
	r.finish()
	doc := decodeOccurrenceDocument(t, output.String())
	if len(doc.Occurrences) != 1 {
		t.Fatal(doc)
	}
	got := doc.Occurrences[0]
	if got.ID == nil || *got.ID != diagnostics.MLIRLoweringUnavailable || got.Class != diagnostics.ClassCompilerCapability ||
		got.Arguments["callable"] != "Raw" || got.Arguments["mlir_detail"] != failure.Error() || got.Primary == nil || got.Primary.Span.Start.Line != 2 || got.Arguments["proof_state"] != "" {
		t.Fatal(got)
	}
}
