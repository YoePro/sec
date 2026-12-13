package sema

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestArenaClosedCalleeDemand verifies source-order-independent, domain-specific
// bounds through closed helpers, with safe sums over callee Reset windows.
// Open loops stay unknown and target layout supplies size/alignment.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§79–81,130,155.
func TestArenaClosedCalleeDemand(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/arena_demand_callees.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(fmt.Sprintf("%s/%s", arch, depth), func(t *testing.T) {
				parsed := parser.New(lexer.NewWithFile(string(data), "arena_demand_callees.sec")).Parse()
				if parsed.HasErrors {
					t.Fatal(parsed.Diagnostics)
				}
				// Analyze callers before helpers at one depth; declaration order
				// must not affect final-body summary lookup.
				if depth == AnalysisStandard {
					for left, right := 1, len(parsed.Program.Statements)-1; left < right; left, right = left+1, right-1 {
						parsed.Program.Statements[left], parsed.Program.Statements[right] = parsed.Program.Statements[right], parsed.Program.Statements[left]
					}
				}
				a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
				if errs := a.Analyze(parsed.Program); len(errs) != 0 {
					t.Fatal(errs)
				}
				identities, _ := json.Marshal(a.GeneratedIdentities())
				want := map[string]int64{"Simple": 4, "Static": 4, "Forwarded": 8, "Branched": 9, "Repeated": 12, "ResetWindows": 13, "Separated": 4, "Alias": 4, "TargetWidth": int64(plan.PointerWidthBits/8)*2 - 1}
				for _, statement := range parsed.Program.Statements {
					fn, ok := statement.(*ast.FunctionDeclaration)
					if !ok {
						continue
					}
					name := fn.Name.Value
					if name == "Unknown" {
						summaries := a.ArenaDemandSummariesOf(fn.Body)
						if len(summaries) != 1 || summaries[0].Kind != "unknown" || summaries[0].Bytes != nil {
							t.Fatal(summaries)
						}
					}
					if name == "SeparateDomains" {
						summaries := a.ArenaDemandSummariesOf(fn.Body)
						counts := map[int64]bool{}
						for _, s := range summaries {
							if s.Kind != "constant" || s.Bytes == nil {
								t.Fatal(summaries)
							}
							counts[s.Bytes.Int64()] = true
						}
						if len(summaries) != 2 || !counts[4] || !counts[9] {
							t.Fatal(summaries)
						}
					}
					bytes, check := want[name]
					if !check {
						continue
					}
					summaries := a.ArenaDemandSummariesOf(fn.Body)
					if len(summaries) != 1 || summaries[0].Kind != "constant" || summaries[0].Bytes == nil || summaries[0].Bytes.Int64() != bytes || summaries[0].CapacityBytes.Int64() != 128 {
						t.Fatalf("%s: %+v, want %d bytes", name, summaries, bytes)
					}
					summaries[0].Bytes.SetInt64(999)
					if a.ArenaDemandSummariesOf(fn.Body)[0].Bytes.Int64() != bytes {
						t.Fatal("query aliases demand")
					}
					delete(want, name)
				}
				if len(want) != 0 {
					t.Fatal("missing functions", want)
				}
				// A missing represented callee body must revoke the refinement.
				bodies := a.arenaDemandBodies
				a.arenaDemandBodies = nil
				for _, statement := range parsed.Program.Statements {
					if fn, ok := statement.(*ast.FunctionDeclaration); ok && fn.Name.Value == "Simple" {
						summaries := a.ArenaDemandSummariesOf(fn.Body)
						if len(summaries) != 1 || summaries[0].Kind != "unknown" || summaries[0].Bytes != nil {
							t.Fatal("missing body became a bound", summaries)
						}
					}
				}
				a.arenaDemandBodies = bodies
				after, _ := json.Marshal(a.GeneratedIdentities())
				if string(after) != string(identities) {
					t.Fatal("query allocated identities")
				}
				emptySource, err := os.ReadFile("../../testdata/sema/arena_summary_empty.sec")
				if err != nil {
					t.Fatal(err)
				}
				empty := parser.New(lexer.NewWithFile(string(emptySource), "empty.sec")).Parse()
				if errs := a.Analyze(empty.Program); len(errs) != 0 {
					t.Fatal(errs)
				}
				if len(a.arenaDemandBodies) != 1 || len(a.ArenaDemandReports()) != 0 {
					t.Fatal("stale callee bodies/reports")
				}
			})
		}
	}
}
