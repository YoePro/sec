package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// A real finite specialization demand exceeding a compiler budget retains a
// registered resource-limit identity under pipeline wrapping, with no claim of
// source invalidity, semantic non-convergence or unsupported lowering.
// Rules: rules/compiler/monomorphization.md — §§18.7,20.3;
// rules/tooling/diagnostics.md — §§9,14,28.
func TestSpecializationResourcePipelineDiagnostic(t *testing.T) {
	data, err := os.ReadFile("../../testdata/generics/closure_boundary/budget.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(string(data), "budget.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	a := sema.NewAnalyzer()
	if errs := a.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	module, err := semantic.Build(parsed.Program, a, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 17, SpecializationLimit: 1})
	if module != nil || err == nil {
		t.Fatal("expected finite graph to exceed compiler budget")
	}
	for _, format := range []diagnosticOutputFormat{diagnosticFormatHuman, diagnosticFormatJSON} {
		var output bytes.Buffer
		reporter := &diagnosticReporter{format: format, output: &output}
		reporter.pipelineError("semantic-ir", fmt.Errorf("building the concrete generic module: %w", err))
		reporter.finish()
		if format == diagnosticFormatHuman {
			if !strings.Contains(output.String(), diagnostics.SpecializationResourceLimit) || !strings.Contains(output.String(), "resource limit 1") || strings.Contains(output.String(), "[unsupported-lowering]") {
				t.Fatal(output.String())
			}
			continue
		}
		if len(reporter.occurrences) != 1 {
			t.Fatal(output.String())
		}
		d := reporter.occurrences[0]
		if d.ID == nil || *d.ID != diagnostics.SpecializationResourceLimit || d.Unregistered || d.Arguments["diagnostic_class"] != "resource-limit" || d.Arguments["resource"] != "generic-specializations" || d.Arguments["limit"] != "1" || d.Arguments["requested"] != "2" || d.Arguments["proof_state"] != "" || d.Arguments["category"] != "" || d.Primary == nil || d.Primary.Span.Start.Line != 4 || len(d.Help) != 1 || len(d.Notes) != 1 {
			t.Fatalf("lost resource classification: %+v", d)
		}
		if format == diagnosticFormatJSON {
			doc := decodeOccurrenceDocument(t, output.String())
			if doc.Summary.Errors != 1 || len(doc.Occurrences) != 1 {
				t.Fatal(output.String())
			}
		}
	}
}
