package sema

import (
	"os"
	"slices"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// An address is never truncated: a wider integer needs a proof that it fits
// the pointer width, and only an integer that holds a complete address
// receives one. The same source is judged per target.
// Rules: rules/memory/raw_pointers.md — § 9(4)-(7), (9).
func TestRawAddressConversionsKeepEveryBit(t *testing.T) {
	const fixture = "../../testdata/sema/raw_pointer_address_width.sec"
	source, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		os, arch string
		lines    []int
	}{
		{"linux", "amd64", []int{42}},
		{"linux", "armv7", []int{34, 38}},
		{"baremetal", "cortex-m3", []int{34, 38}},
	} {
		t.Run(test.os+"-"+test.arch, func(t *testing.T) {
			definition, found := target.Find(target.Target{OS: test.os, Arch: test.arch})
			if !found {
				t.Fatal("unknown target")
			}
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			parsed := parser.New(lexer.NewWithFile(string(source), fixture)).Parse()
			if parsed.HasErrors {
				t.Fatal(parsed.Diagnostics)
			}
			var lines []int
			for _, problem := range NewAnalyzerWithScalarPlanAndDepth(plan, AnalysisStandard).Analyze(parsed.Program) {
				if problem.ID != diagnostics.ConversionUnavailable {
					t.Errorf("unexpected %s: %s", problem.ID, problem.Message)
				}
				lines = append(lines, problem.Line)
			}
			if !slices.Equal(lines, test.lines) {
				t.Errorf("rejected lines %v, want %v", lines, test.lines)
			}
		})
	}
}
