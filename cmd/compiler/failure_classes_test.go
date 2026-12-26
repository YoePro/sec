package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/ir/semantic"
)

// Generic compilation fails in five ways a client must tell apart: an error of
// the template, an error of one instantiation, a missing implementation,
// objects that do not fit together and a broken compiler invariant.
// Rules: rules/compiler/generics_lowering.md — § 8;
// rules/compiler/compiler.md — §§ 55(4), 81, 94(14).
func TestGenericFailureClasses(t *testing.T) {
	report := func(stage string, err error) emittedOccurrence {
		t.Helper()
		var output bytes.Buffer
		reporter := &diagnosticReporter{format: diagnosticFormatJSON, output: &output}
		reporter.pipelineError(stage, err)
		reporter.finish()
		doc := decodeOccurrenceDocument(t, output.String())
		if len(doc.Occurrences) != 1 {
			t.Fatal(doc)
		}
		return doc.Occurrences[0]
	}
	for _, test := range []struct {
		stage string
		err   error
		want  diagnostics.DiagnosticClass
		help  bool
	}{
		{"semantic IR", &semantic.SpecializationTraceError{Trace: []string{"F[int]"}, Err: &semantic.UnsupportedFeatureError{Feature: "operation"}}, diagnostics.ClassCompilerCapability, true},
		{"semantic IR", errors.New("missing resolved function F"), diagnostics.ClassICE, true},
		{"semantic IR verification/serialization", fmt.Errorf("function main::F: %w", errors.New("call argument type mismatch")), diagnostics.ClassICE, true},
		{"Sec MLIR lowering", errors.New("call result mismatch"), diagnostics.ClassICE, true},
		{"semantic IR", &fs.PathError{Op: "open", Path: "x", Err: os.ErrNotExist}, diagnostics.ClassUnclassified, false},
		{"object code generation", errors.New("clang failed"), diagnostics.ClassUnclassified, false},
		{moduleABIStage, errors.New("call plans differ"), diagnostics.ClassLink, false},
	} {
		if got := report(test.stage, test.err); got.Class != test.want || (len(got.Help) != 0) != test.help {
			t.Errorf("%s: %v: class %s, help %v", test.stage, test.err, got.Class, got.Help)
		}
	}
	for source, notes := range map[string]bool{
		"module main\nfn Bad[T](v: T) int { discard v\nreturn missing }\nfn main() int { return Bad(1) }\n":                                                     false,
		"module main\nfn Two(a: int, b: int) int { return a + b }\nfn Bad[...T](values: ...T) int { return Two(values...) }\nfn main() int { return Bad(1) }\n": true,
	} {
		file := filepath.Join(t.TempDir(), "main.sec")
		if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		_, output, code := runCLIForDiagnostics(t, "check", file, "--diagnostic-format", "json")
		doc := decodeOccurrenceDocument(t, output)
		if code != 3 || len(doc.Occurrences) == 0 {
			t.Fatal(code, output)
		}
		first := doc.Occurrences[0]
		// A template error stands alone in the template; an instantiation error
		// stands at the call and points into the template.
		if first.Class != diagnostics.ClassSource && first.Class != diagnostics.ClassUnclassified || (len(first.Related) != 0) != notes {
			t.Errorf("class %s related %v: %s", first.Class, first.Related, output)
		}
	}
}
