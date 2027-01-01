package sema

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestSpawnExecutionRequirements checks child versus creator requirements at
// every analysis depth; deferred creation is the same boundary as eager spawn.
// Rules: rules/concurrency/cancellation.md §24A(10); MD-138 T31-T36.
func TestSpawnExecutionRequirements(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			for _, tc := range []struct {
				name              string
				logical, physical int
				boundary          bool
			}{{"valid", 0, 0, false}, {"thread_invalid", 2, 0, true}, {"thread_from_task_invalid", 1, 0, true}, {"argument_invalid", 1, 0, false}, {"process_invalid", 1, 1, true}} {
				t.Run(fmt.Sprintf("%s/%s/width%d", depth, tc.name, width), func(t *testing.T) {
					data, err := os.ReadFile("../../testdata/sema/spawn_execution_requirements/" + tc.name + "/main.sec")
					if err != nil {
						t.Fatal(err)
					}
					p := parser.New(lexer.NewWithFile(string(data), tc.name+".sec")).Parse()
					if p.HasErrors {
						t.Fatal(p.Diagnostics)
					}
					plan, err := (layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: map[uint16]string{32: "386", 64: "amd64"}[width], Profile: "hosted", Allocation: layout.AssumedAllocation("hosted"), PointerWidthBits: width, Endianness: layout.LittleEndian}).WithPhysicalThreadCapability(layout.PhysicalThreadCapability{Availability: layout.PhysicalThreadSupported, Provenance: "selected target contract"})
					if err != nil {
						t.Fatal(err)
					}
					a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
					for repeat := 0; repeat < 2; repeat++ {
						errors := a.Analyze(p.Program)
						logical, physical := 0, 0
						for _, e := range errors {
							if e.ID == diagnostics.LogicalTaskContextRequired || e.ID == diagnostics.SpawnExecutionRequirementMismatch && strings.Contains(e.Message, "logical task context") {
								logical++
								if strings.Contains(e.Message, "spawn child") != tc.boundary {
									t.Fatal("wrong execution boundary", e)
								}
							}
							if e.ID == diagnostics.SpawnExecutionRequirementMismatch && strings.Contains(e.Message, "physical-thread context") {
								physical++
							}
							if e.ID == diagnostics.LogicalTaskContextRequired || e.ID == diagnostics.SpawnExecutionRequirementMismatch {
								if e.Help == "" || e.PreviousLine == 0 {
									t.Fatal("missing requirement witness/help", e)
								}
							}
						}
						if logical != tc.logical || physical != tc.physical {
							t.Fatalf("counts %d/%d want %d/%d: %v", logical, physical, tc.logical, tc.physical, errors)
						}
						if tc.name == "valid" && len(errors) != 0 {
							t.Fatal(errors)
						}
					}
				})
			}
		}
	}
}

// TestSpawnPhysicalRequirementProof never turns an absent/unknown selected
// physical-thread contract into proof for a migratable task child.
// Rules: rules/concurrency/spawn.md §8(6); MD-138 T34.
func TestSpawnPhysicalRequirementProof(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/spawn_execution_requirements/physical/main.sec")
	if err != nil {
		t.Fatal(err)
	}
	bare := parser.New(lexer.NewWithFile(string(data), "absent.sec")).Parse()
	if errors := NewAnalyzer().Analyze(bare.Program); len(errors) != 1 || errors[0].ID != diagnostics.SpawnExecutionRequirementMismatch {
		t.Fatalf("missing target facts became proof: %v", errors)
	}
	for _, state := range []layout.PhysicalThreadAvailability{layout.PhysicalThreadUnknown, layout.PhysicalThreadSupported, layout.PhysicalThreadUnsupported} {
		plan, err := (layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: "amd64", Profile: "hosted", Allocation: layout.AssumedAllocation("hosted"), PointerWidthBits: 64, Endianness: layout.LittleEndian}).WithPhysicalThreadCapability(layout.PhysicalThreadCapability{Availability: state, Provenance: "selected contract", Reason: "identity unavailable"})
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.NewWithFile(string(data), "physical.sec")).Parse()
		if p.HasErrors {
			t.Fatal(p.Diagnostics)
		}
		errors := NewAnalyzerWithScalarPlan(plan).Analyze(p.Program)
		want := 1
		if state == layout.PhysicalThreadSupported {
			want = 0
		}
		if len(errors) != want {
			t.Fatal(state, errors)
		}
		if want == 1 && (errors[0].ID != diagnostics.SpawnExecutionRequirementMismatch || !strings.Contains(errors[0].Message, "spawn child")) {
			t.Fatal(errors)
		}
	}
}

// TestSpawnRequirementCheckingBeforeReachability keeps mandatory boundary
// checks independent of optimization or optional analysis work.
// Rules: rules/concurrency/cancellation.md §24A(10); MD-138 §10(3), T45.
func TestSpawnRequirementCheckingBeforeReachability(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/spawn_execution_requirements/unreachable_invalid/main.sec")
	if err != nil {
		t.Fatal(err)
	}
	_, errors := analyzeSourceWithAnalyzerRaw(t, string(data))
	count := 0
	for _, e := range errors {
		if e.ID == diagnostics.SpawnExecutionRequirementMismatch {
			count++
			if !strings.Contains(e.Message, "spawn child") {
				t.Fatal(e)
			}
		}
	}
	if count != 1 {
		t.Fatal(errors)
	}
}
