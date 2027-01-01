package sema

import (
	"fmt"
	"os"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestArenaNoAllocEffectBoundary distinguishes a resolved noalloc profile from
// the transitive source guarantee, with identical behavior at every depth.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§61–62;
// rules/foundations/attributes.md — §§55–59.
func TestArenaNoAllocEffectBoundary(t *testing.T) {
	for _, arch := range []string{"armv7", "amd64"} {
		def, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		scalar, err := def.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		for _, profile := range []string{"hosted", "noalloc"} {
			for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
				for _, negative := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%s/%s/invalid=%v", arch, profile, depth, negative), func(t *testing.T) {
						file := "../../testdata/lowering/package19_noalloc.sec"
						if negative {
							file = "../../testdata/sema/arena_noalloc_effects_invalid.sec"
						}
						source, err := os.ReadFile(file)
						if err != nil {
							t.Fatal(err)
						}
						p := parser.New(lexer.NewWithFile(string(source), file))
						program := p.ParseProgram()
						if len(p.Errors()) != 0 {
							t.Fatal(p.Errors())
						}
						a := NewAnalyzerWithScalarPlanAndDepth(scalar, depth)
						a.AssumeAllocationPolicy(profile)
						errors := a.Analyze(program)
						if !negative {
							if len(errors) != 0 {
								t.Fatal(errors)
							}
							return
						}
						count := 0
						for _, diagnostic := range errors {
							if diagnostic.ID != diagnostics.NoAllocViolation {
								t.Fatalf("unexpected: %+v", diagnostic)
							}
							if diagnostic.Line == 0 || diagnostic.Column == 0 || diagnostic.Help == "" {
								t.Fatalf("incomplete: %+v", diagnostic)
							}
							count++
						}
						if count != 4 {
							t.Fatalf("want four noAlloc violations, got %d: %+v", count, errors)
						}
					})
				}
			}
		}
	}
}
