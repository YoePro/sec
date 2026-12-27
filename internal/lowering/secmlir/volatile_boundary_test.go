package secmlir

import (
	"errors"
	"os"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// volatileModule builds a volatile fixture for a target width.
// Rules: rules/platform/volatile.md §§9–12.
func volatileModule(t *testing.T, name string, width uint16) *semantic.Module {
	t.Helper()
	path := "../../../testdata/semantic_ir/volatile_snapshot/" + name
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(source), path))
	parsed := p.Parse()
	if parsed.HasErrors {
		t.Fatal(p.Errors())
	}
	a := sema.NewAnalyzerWithScalarPlan(testPlan(width))
	if errs := a.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	module, err := semantic.Build(parsed.Program, a, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 23})
	if err != nil {
		t.Fatal(err)
	}
	return module
}

// A volatile access without one exact machine access must fail before
// raw-pointer type erasure or partial output. A physical plan is not implied
// by unsafe authorization or bit width.
// Rules: rules/platform/volatile.md §§9–12; rules/memory/copy_move.md §19.
func TestVolatileEmissionRequiresPhysicalPlan(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		output, err := EmitWithOptions(volatileModule(t, "register.sec", width), testPlan(width), EmitOptions{DialectVersion: 20})
		var unsupported *UnsupportedLoweringError
		if len(output) != 0 || !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "volatile.read needs a verified physical volatile access plan") {
			t.Fatalf("%d-bit output=%q error=%v", width, output, err)
		}
	}
}

// Every source access is one operation with its exact width.
// Rules: rules/platform/volatile.md §§14–15,20–21,41.
func TestVolatileEmissionKeepsEveryAccess(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		output, err := EmitWithOptions(volatileModule(t, "main.sec", width), testPlan(width), EmitOptions{DialectVersion: 20})
		if err != nil {
			t.Fatal(err)
		}
		text := string(output)
		if reads, writes := strings.Count(text, "\"sec.volatile.read\""), strings.Count(text, "\"sec.volatile.write\""); reads != 9 || writes != 2 {
			t.Fatalf("%d-bit: %d reads and %d writes\n%s", width, reads, writes, text)
		}
		if strings.Contains(text, "sec.raw_ptr.read") || strings.Count(text, "access_bytes = 4 : i32") < 10 {
			t.Fatalf("%d-bit: access lost its identity or width\n%s", width, text)
		}
	}
}
