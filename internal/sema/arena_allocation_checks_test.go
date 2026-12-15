package sema

import (
	"fmt"
	"math/big"
	"os"
	"reflect"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestArenaAllocationCheckPlans exercises independent state/epoch contracts,
// exact and dynamic extents, immutable snapshots, and all analysis depths on
// actual 32/64-bit target layouts, including branches, loops and deferred Reset.
// Rules: rules/memory/arena.md §§16–17,22,31,39; P19 §§70–76,121,139–140.
func TestArenaAllocationCheckPlans(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/arena_allocation_checks.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		scalar, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(fmt.Sprintf("%s/%s", arch, depth), func(t *testing.T) {
				p := parser.New(lexer.NewWithFile(string(data), "checks.sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				// Reanalysis must not retain facts from the previous Analyzer.
				for run := 0; run < 2; run++ {
					a := NewAnalyzerWithScalarPlanAndDepth(scalar, depth)
					errors := a.Analyze(program)
					if len(errors) != 0 {
						t.Fatal(errors)
					}
					identities := fmt.Sprintf("%#v", a.placeIdentities)
					allocations, resets, releases := 0, 0, 0
					for call, stored := range a.arenaOperationPlans {
						plan, ok := a.ResolvedArenaOperationPlanOf(call)
						if !ok || !reflect.DeepEqual(stored, plan) {
							t.Fatal("plan snapshot differs")
						}
						if plan.OwnershipClass != CopyMoveOnly || plan.DestructionPlan != ResolveDestructionPlans(plan.OwnerType).Root {
							t.Fatal("lost canonical P17 owner/destruction plan")
						}
						if plan.Operation == ArenaOperationReset || plan.Operation == ArenaOperationRelease {
							if plan.DependencyProof == "" {
								t.Fatal("missing resolved dependency check")
							}
						} else if plan.DependencyProof != "" {
							t.Fatal("invented dependency proof")
						}
						if plan.BackingKind == "none" {
							if plan.Capacity.Source != ArenaCapacityDefault || plan.Capacity.BackingBytes == nil || plan.Capacity.BackingBytes.Sign() != 0 || !plan.Capacity.RetainsBackingOnReset {
								t.Fatal("default lost its fixed zero capacity or Reset contract")
							}
							plan.Capacity.BackingBytes.SetInt64(999)
							again, _ := a.ResolvedArenaOperationPlanOf(call)
							if !reflect.DeepEqual(stored, again) {
								t.Fatal("shared default capacity")
							}
						}
						if plan.StateTransition != ArenaStateTransitionOf(plan.Operation) {
							t.Fatal("missing state semantics", plan.Operation)
						}
						if plan.Operation != ArenaOperationCreate && (plan.StateBefore != 0 || plan.StateAfter != 0) {
							t.Fatal("AST visit or epoch count became a runtime state version", plan.Operation)
						}
						switch plan.Operation {
						case ArenaOperationNew, ArenaOperationAlloc:
							allocations++
							if !plan.HasResolvedAllocationChecks() || plan.AllocationChecks.OffsetBits != scalar.PointerWidthBits || plan.EpochBefore != plan.EpochAfter {
								t.Fatal("incomplete checked allocation or changed epoch", plan)
							}
							if plan.Count != nil {
								want := new(big.Int).Mul(plan.Count, plan.ElementLayout.SizeBytes)
								if plan.AllocationChecks.ExactPayloadBytes.Cmp(want) != 0 {
									t.Fatal("wrong payload extent")
								}
								plan.AllocationChecks.ExactPayloadBytes.SetInt64(999)
							} else if plan.AllocationChecks.ExactPayloadBytes != nil {
								t.Fatal("dynamic count gained an exact payload")
							}
							plan.AllocationChecks.CheckedEndOffset = false
							again, _ := a.ResolvedArenaAllocationPlanOf(call)
							if !reflect.DeepEqual(stored, again) {
								t.Fatal("query shares checked arithmetic")
							}
						case ArenaOperationReset:
							resets++
							if plan.EpochBefore == plan.EpochAfter || plan.EpochAdvance.Form == "" {
								t.Fatal("missing epoch advance")
							}
						case ArenaOperationRelease:
							releases++
							if !plan.EndsDomain || !plan.ConsumesOwner {
								t.Fatal("release is not terminal")
							}
						}
					}
					if allocations != 5 || resets != 3 || releases != 1 {
						t.Fatalf("plans: %d allocations, %d resets, %d releases", allocations, resets, releases)
					}
					if fmt.Sprintf("%#v", a.placeIdentities) != identities {
						t.Fatal("query allocated an identity")
					}
				}
			})
		}
	}
}

// TestArenaAllocationChecksRejectIncompleteFacts keeps partial/forged arithmetic
// from granting lowering readiness, without mistaking exact payload for a fit or
// representability certificate. Runtime checks remain even for oversized extents.
// Rules: rules/memory/arena.md §§16–17,22,31; P19 §§71,73,90–93.
func TestArenaAllocationChecksRejectIncompleteFacts(t *testing.T) {
	analyzer := NewAnalyzer()
	analyzer.targetCapabilityPlan.PointerWidthBits = 32
	plan := ResolvedArenaOperationPlan{Count: big.NewInt(3), ElementLayout: &ArenaElementLayout{SizeBytes: big.NewInt(8), AlignBytes: big.NewInt(8)}}
	plan.AllocationChecks = analyzer.arenaAllocationChecks(plan)
	if !plan.HasResolvedAllocationChecks() {
		t.Fatal("baseline missing checks")
	}
	mutations := map[string]func(*ResolvedArenaOperationPlan){
		"missing":                    func(p *ResolvedArenaOperationPlan) { p.AllocationChecks = nil },
		"width":                      func(p *ResolvedArenaOperationPlan) { p.AllocationChecks.OffsetBits = 0 },
		"multiply":                   func(p *ResolvedArenaOperationPlan) { p.AllocationChecks.CheckedMultiply = false },
		"alignment":                  func(p *ResolvedArenaOperationPlan) { p.AllocationChecks.CheckedAlignUp = false },
		"offset":                     func(p *ResolvedArenaOperationPlan) { p.AllocationChecks.CheckedEndOffset = false },
		"capacity":                   func(p *ResolvedArenaOperationPlan) { p.AllocationChecks.CheckCapacity = false },
		"publication":                func(p *ResolvedArenaOperationPlan) { p.AllocationChecks.InitializeBeforeCommit = false },
		"zero count":                 func(p *ResolvedArenaOperationPlan) { p.AllocationChecks.ZeroCountSkipsStorage = false },
		"wrong payload":              func(p *ResolvedArenaOperationPlan) { p.AllocationChecks.ExactPayloadBytes.SetInt64(1) },
		"negative count":             func(p *ResolvedArenaOperationPlan) { p.Count.SetInt64(-1) },
		"missing alignment":          func(p *ResolvedArenaOperationPlan) { p.ElementLayout.AlignBytes = nil },
		"zero alignment":             func(p *ResolvedArenaOperationPlan) { p.ElementLayout.AlignBytes.SetInt64(0) },
		"runtime fabricated payload": func(p *ResolvedArenaOperationPlan) { p.Count = nil },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			copy := snapshotResolvedArenaOperationPlan(plan)
			mutate(&copy)
			if copy.HasResolvedAllocationChecks() {
				t.Fatal("incomplete arithmetic accepted")
			}
		})
	}
	plan.Count = new(big.Int).Lsh(big.NewInt(1), 100)
	plan.AllocationChecks = analyzer.arenaAllocationChecks(plan)
	if !plan.HasResolvedAllocationChecks() || plan.AllocationChecks.ExactPayloadBytes.BitLen() != 104 {
		t.Fatal("payload truncated to host or target width")
	}
	analyzer.targetCapabilityPlan.PointerWidthBits = 0
	if analyzer.arenaAllocationChecks(plan) != nil {
		t.Fatal("unknown target gained an offset width")
	}
}
