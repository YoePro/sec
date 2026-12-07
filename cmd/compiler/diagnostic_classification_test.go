package main

import (
	"bytes"
	"errors"
	"fmt"
	"sec/internal/diagnostics"
	"sec/internal/linking"
	"sec/internal/sema"
	"strings"
	"testing"
)

// TestDiagnosticClassesCLI exercises all classes through real reporting adapters,
// including joined/wrapped owners, with misleading identical English messages.
// Rules: rules/compiler/compiler.md §§73,80–81; rules/tooling/diagnostics.md §§8,14,16.
func TestDiagnosticClassesCLI(t *testing.T) {
	ids := []string{diagnostics.ConfigurationStackInvalidTable, diagnostics.UseAfterDiscard, diagnostics.AtomicTargetCapability,
		diagnostics.CompilerCapabilityUnavailable, diagnostics.LinkToolchainInvocation, diagnostics.LinkResolution, diagnostics.CompileTimeCompilerInvariantFailure, diagnostics.CompileTimeResourceLimit}
	var out bytes.Buffer
	r := &diagnosticReporter{format: diagnosticFormatJSON, output: &out}
	for _, id := range ids {
		r.pipelineError("ignored-stage", fmt.Errorf("context: %w", sema.Error{ID: id, Message: "source target compiler toolchain ICE", Line: 2, Column: 3}))
	}
	r.pipelineError("type-error", errors.New("compiler invariant source target link failure"))
	r.finish()
	doc := decodeOccurrenceDocument(t, out.String())
	if len(doc.Occurrences) != len(ids)+1 {
		t.Fatal(doc)
	}
	seen := map[string]bool{}
	for _, o := range doc.Occurrences {
		if o.ID == nil {
			if o.Class != diagnostics.ClassUnclassified {
				t.Fatal(o)
			}
			continue
		}
		if o.Class != diagnostics.Classify(*o.ID) || o.Primary.Span.Start.Line != 2 || o.Severity != diagnostics.SeverityError {
			t.Fatal(o)
		}
		seen[*o.ID] = true
	}
	if len(seen) != len(ids) {
		t.Fatal(seen)
	}
	for _, kind := range []linking.FailureClass{linking.ToolchainInvocationFailure, linking.LinkResolutionFailure} {
		out.Reset()
		r = &diagnosticReporter{format: diagnosticFormatJSON, output: &out}
		f := &linking.Failure{Class: kind, Tool: "linker", Detail: "type error"}
		r.pipelineError("build", errors.Join(fmt.Errorf("wrapped: %w", f)))
		r.finish()
		if got := decodeOccurrenceDocument(t, out.String()).Occurrences[0].Class; got != diagnostics.Classify(f.DiagnosticID()) {
			t.Fatal(got)
		}
	}
	out.Reset()
	r = &diagnosticReporter{format: diagnosticFormatHuman, output: &out}
	r.semaDiagnostic(sema.Error{ID: diagnostics.CompileTimeCompilerInvariantFailure}, "compiler failed\n")
	if !strings.HasPrefix(out.String(), "[internal-compiler-error] ") {
		t.Fatal(out.String())
	}
	c := buildDiagnosticCatalog()
	for _, d := range c.Definitions {
		if d.Class != diagnostics.Classify(d.ID) {
			t.Fatal(d)
		}
	}
}
