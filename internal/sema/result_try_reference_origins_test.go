package sema

import (
	"fmt"
	"os"
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"strings"
	"testing"
)

// TestResultTryRecoveryOrigins retains both Arena and automatic dependencies
// in the value type and saved try plans. A mixed origin set must not masquerade
// as one representable Arena policy. Queries remain detached and identity-free.
// Rules: rules/errors/errorhandling.md §§21–22; lifetime_analysis.md §11;
// rules/mlir/packages/sec-mlir-dialect_package15.md §§102–103.
func TestResultTryRecoveryOrigins(t *testing.T) {
	source, err := os.ReadFile("../../testdata/lowering/package19_discard_mixed_origin.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{string(source), strings.ReplaceAll(string(source), "Err(_) => ref mut fallback[..]", "Err(_) => {\n            let recovered := ref mut fallback[..]\n            recovered\n        }")} {
		for _, arch := range []string{"armv7", "amd64"} {
			def, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			scalar, err := def.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
				t.Run(fmt.Sprintf("%s/%s", arch, depth), func(t *testing.T) {
					p := parser.New(lexer.NewWithFile(string(source), "recovery.sec"))
					program := p.ParseProgram()
					if len(p.Errors()) != 0 {
						t.Fatal(p.Errors())
					}
					for run := 0; run < 2; run++ {
						a := NewAnalyzerWithScalarPlanAndDepth(scalar, depth)
						if errors := a.Analyze(program); len(errors) != 0 {
							t.Fatal(errors)
						}
						identities := fmt.Sprintf("%#v", a.placeIdentities)
						tries, reads := 0, 0
						err := walk.Inspect(program, func(node any) error {
							if expr, ok := node.(*ast.TryExpression); ok {
								plan, known := a.ResolvedTryPlanOf(expr)
								if !known {
									t.Fatal("missing try plan")
								}
								counts := map[StorageOrigin]int{}
								for _, origin := range plan.SuccessType.ReferenceOriginAlternatives {
									counts[origin.Storage]++
								}
								if counts[StorageOriginArena] != 1 || counts[StorageOriginAutomatic] != 1 {
									t.Fatalf("lost origins: %+v", plan.SuccessType.ReferenceOriginAlternatives)
								}
								plan.SuccessType.ReferenceOriginAlternatives[0].Name = "corrupted"
								again, _ := a.ResolvedTryPlanOf(expr)
								if again.SuccessType.ReferenceOriginAlternatives[0].Name == "corrupted" {
									t.Fatal("query shared origins")
								}
								tries++
							}
							if id, ok := node.(*ast.Identifier); ok && id.Value == "values" {
								if facts, known := a.ResolvedHolderReadOf(id); known {
									if facts.Checkable() || facts.Provenance != ReferenceProvenanceUnknown {
										t.Fatal("mixed validity received a single-policy certificate")
									}
									reads++
								}
							}
							return nil
						})
						if err != nil {
							t.Fatal(err)
						}
						if tries != 1 || reads != 1 {
							t.Fatalf("queries: tries=%d reads=%d", tries, reads)
						}
						if fmt.Sprintf("%#v", a.placeIdentities) != identities {
							t.Fatal("queries allocated identities")
						}
					}
				})
			}
		}
	}
}

// TestResultTryRecoveryOriginSafety rejects mutation of recovered storage and
// escape through a caller-supplied Arena success origin. Every continuing
// handler origin participates in borrowing and lifetime checks.
// Rules: rules/memory/borrowing.md §§8.1–8.2; lifetime_analysis.md §11;
// rules/errors/errorhandling.md §§21–22.
func TestResultTryRecoveryOriginSafety(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/result_recovery_origins_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		def, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		scalar, err := def.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			p := parser.New(lexer.NewWithFile(string(data), "invalid.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithScalarPlanAndDepth(scalar, depth)
			errors := a.Analyze(program)
			counts := map[string]int{}
			for _, e := range errors {
				counts[e.ID]++
				if e.Help == "" {
					t.Fatalf("missing help: %+v", e)
				}
			}
			if len(errors) != 2 || counts[diagnostics.BorrowMutationConflict] != 1 || counts[diagnostics.EscapeLocalStorage] != 1 {
				t.Fatalf("%s/%s: %v", arch, depth, errors)
			}
		}
	}
}

// TestResultSameArenaRecoveryOrigins preserves representable same-domain and
// same-epoch joins even when reborrows come from different source sites.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md §102; arena.md §18.
func TestResultSameArenaRecoveryOrigins(t *testing.T) {
	data, err := os.ReadFile("../../testdata/lowering/package19_discard.sec")
	if err != nil {
		t.Fatal(err)
	}
	def, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := def.ScalarPlan()
	a, p, errs := analyzeArenaEpoch(t, string(data), plan)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	reads := 0
	err = walk.Inspect(p, func(n any) error {
		if id, ok := n.(*ast.Identifier); ok && id.Value == "values" {
			if facts, known := a.ResolvedHolderReadOf(id); known {
				if facts.Validity != ReferenceValidityDynamicEpoch || facts.InvalidationDomain == 0 || facts.EpochDependency == 0 {
					t.Fatal("same-Arena recovery lost its epoch policy")
				}
				typ, _ := a.ResolvedTypeOf(id)
				for _, origin := range typ.ReferenceOriginAlternatives {
					if origin.Storage != StorageOriginArena {
						t.Fatal("reborrow became holder storage")
					}
				}
				reads++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if reads != 2 {
		t.Fatalf("read count %d", reads)
	}
}

// TestUniformArenaOriginJoinRejectsConflictingValidity requires exact domain and
// generation agreement. Equal provenance or storage spelling alone is not proof.
// Rules: rules/memory/arena.md §§18,38; P15 §102.
func TestUniformArenaOriginJoinRejectsConflictingValidity(t *testing.T) {
	first := ReferenceOriginAlternative{Name: "domain-a", Storage: StorageOriginArena, Generation: 3}
	for name, other := range map[string]ReferenceOriginAlternative{
		"another domain": {Name: "domain-b", Storage: StorageOriginArena, Generation: 3},
		"another epoch":  {Name: "domain-a", Storage: StorageOriginArena, Generation: 4},
		"local storage":  {Name: "domain-a", Storage: StorageOriginAutomatic, Generation: 3},
		"unknown domain": {Storage: StorageOriginArena, Generation: 3},
	} {
		if _, _, ok := uniformArenaOriginJoin([]ReferenceOriginAlternative{first, other}); ok {
			t.Fatal(name, "acquired a uniform epoch certificate")
		}
	}
	if _, _, ok := uniformArenaOriginJoin(nil); ok {
		t.Fatal("empty origin set acquired a certificate")
	}
}
