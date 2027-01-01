package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestExecutionRequirementRootThreadProof validates a declared indirect
// contract against target evidence even when no Thread.Current body exists.
// Rules: rules/concurrency/cancellation.md — §24A(6),(9); MD-138 T22,T39,T45;
// rules/platform/platform_model.md — §9.
func TestExecutionRequirementRootThreadProof(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/execution_requirement_roots/physical/main.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for _, state := range []layout.PhysicalThreadAvailability{layout.PhysicalThreadSupported, layout.PhysicalThreadUnknown, layout.PhysicalThreadUnsupported} {
			plan, err := (layout.ResolvedScalarPlan{TargetOS: "test-os", TargetArch: "test-arch", Profile: "selected-profile", Allocation: layout.AssumedAllocation("selected-profile"), PointerWidthBits: 64, Endianness: layout.LittleEndian}).WithPhysicalThreadCapability(layout.PhysicalThreadCapability{Availability: state, Provenance: "target contract", Reason: "physical identity unavailable"})
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(string(data), "root.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
			for run := 0; run < 2; run++ {
				errors := a.Analyze(program)
				if state != layout.PhysicalThreadUnsupported {
					if len(errors) != 0 {
						t.Fatal(depth, state, errors)
					}
					continue
				}
				if len(errors) != 1 || errors[0].ID != diagnostics.PhysicalThreadCapability || !strings.Contains(errors[0].Message, "selected-profile") || errors[0].Help == "" || errors[0].PreviousLine == 0 {
					t.Fatal(depth, state, errors)
				}
			}
		}
	}
}

// TestExecutionRequirementRootConformance distinguishes invocation from
// transport/closure construction and enforces context independently of depth.
// A declared contract cannot legalize independently prohibited cancellation.
// Rules: rules/concurrency/cancellation.md — §24A(6),(9); MD-138 T22–T25,T38–T39.
func TestExecutionRequirementRootConformance(t *testing.T) {
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for _, fixture := range []string{"valid", "invalid", "defer_invalid"} {
			data, err := os.ReadFile("../../testdata/sema/execution_requirement_roots/" + fixture + "/main.sec")
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(string(data), fixture+".sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			plan, err := (layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: "amd64", Profile: "hosted", Allocation: layout.AssumedAllocation("hosted"), PointerWidthBits: 64, Endianness: layout.LittleEndian}).WithPhysicalThreadCapability(layout.PhysicalThreadCapability{Availability: layout.PhysicalThreadSupported, Provenance: "target contract"})
			if err != nil {
				t.Fatal(err)
			}
			a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
			errors := a.Analyze(program)
			switch fixture {
			case "valid":
				if len(errors) != 0 {
					t.Fatal(depth, errors)
				}
			case "invalid":
				if len(errors) != 2 {
					t.Fatal(depth, errors)
				}
				for _, e := range errors {
					if e.ID != diagnostics.LogicalTaskContextRequired || e.Help == "" {
						t.Fatal(e)
					}
				}
			case "defer_invalid":
				if len(errors) != 1 || !strings.Contains(errors[0].Message, "cancel") || !strings.Contains(errors[0].Message, "defer") {
					t.Fatal(depth, errors)
				}
			}
		}
	}
}
