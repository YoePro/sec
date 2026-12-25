package sema

import (
	"context"
	"fmt"
	"os"
	"sec/internal/testsupport"
	"testing"
	"time"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestReferenceStoreLifetimes distinguishes a proven common referent lifetime
// from two independent borrowed authorities; no source lifetime names are used.
// Rules: rules/memory/references.md §§7,10; rules/memory/lifetime_analysis.md §§12-15,29;
// rules/compiler/compiler_testing.md §§13–14,44–45,53–54,67.
func TestReferenceStoreLifetimes(t *testing.T) {
	metadata, err := os.Open("../../testdata/compiler_testing/reference_stores.json")
	if err != nil {
		t.Fatal(err)
	}
	defer metadata.Close()
	suite, err := testsupport.DecodeCompilerSuite(metadata)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	observe := referenceStoreCompilerObservation
	opts := testsupport.CompilerScheduleOptions{Shards: 1, Repeat: 2, RandomOrder: true, Seed: 117}
	runs, err := testsupport.RunIsolatedCompilerSuite(ctx, os.DirFS("../../testdata"), suite, opts, t.TempDir(), t.TempDir(), observe)
	if err != nil {
		t.Fatal(err)
	}
	histories := map[string]*testsupport.CompilerCellHistory{}
	total := 0
	for _, run := range runs {
		if err := testsupport.RequireCompilerSuitePass(suite, []string{run.Schedule.CaseID}, run.Results); err != nil {
			root := t.TempDir()
			for _, result := range run.Results {
				if result.State == "failed" || result.State == "infrastructure-failure" || result.State == "timed-out" {
					if _, artifactErr := testsupport.WriteCompilerFailureArtifacts(root, result); artifactErr != nil {
						t.Error(artifactErr)
					}
				}
			}
			t.Fatal(err)
		}
		for _, result := range run.Results {
			history := histories[result.Cell.ID]
			if history == nil {
				history = &testsupport.CompilerCellHistory{CellID: result.Cell.ID}
				histories[result.Cell.ID] = history
			}
			history.Attempts = append(history.Attempts, result)
			total++
		}
	}
	evidence := []testsupport.CompilerCellHistory{}
	for _, history := range histories {
		evidence = append(evidence, *history)
	}
	obligations := []testsupport.CompilerObligation{{ID: "reference-store-lifetime-safety", Owner: "frontend.destruction", Rule: "rules/memory/lifetime_analysis.md §§12–15,29", Bindings: []testsupport.CompilerEvidenceBinding{{CaseID: "sema.reference-stores.valid", RequirementID: "mandatory-lifetime-safety-at-all-depths"}, {CaseID: "sema.reference-stores.invalid", RequirementID: "mandatory-lifetime-safety-at-all-depths"}}}}
	graph, err := testsupport.AuditCompilerEvidence(suite, obligations, evidence)
	if err != nil || len(graph) != 1 || !graph[0].Satisfied || len(graph[0].Cells) != 6 || len(runs) != 4 || total != 12 {
		t.Fatalf("expected six required cells and twelve actual repeated observations: graph=%v runs=%d total=%d err=%v", graph, len(runs), total, err)
	}
	for _, cell := range graph[0].Cells {
		if cell.Attempts != 2 {
			t.Fatal("repeat lost evidence", cell)
		}
	}

}

// TestReferenceStoreRegressionReduction exercises the shared lifecycle machinery
// against the real parser/Sema failure predicate of BUG-000070. Candidate parser
// failures and unrelated semantic diagnostics cannot stand in for the store hole.
// Rules: rules/compiler/compiler_testing.md §§62–66;
// rules/memory/lifetime_analysis.md §§12–15,29.
func TestReferenceStoreRegressionReduction(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/reference_stores/invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	provenance := referenceStoreRegressionProvenance()
	predicate := provenance.Predicate
	if err := provenance.Validate(); err != nil {
		t.Fatal(err)
	}
	catalog, err := testsupport.NewCorpusCatalog([]testsupport.CorpusCase{{ID: provenance.CaseID, Input: provenance.PreservedInput, Oracle: provenance.CurrentOracle, Roles: []testsupport.CorpusRole{testsupport.CorpusConformance, testsupport.CorpusRegression}, Regression: &provenance}})
	if err != nil {
		t.Fatal(err)
	}
	regressions, err := catalog.Select(testsupport.CorpusRegression)
	if err != nil || len(regressions) != 1 {
		t.Fatal(regressions, err)
	}
	conformance, err := catalog.Select(testsupport.CorpusConformance)
	if err != nil || len(conformance) != 1 || conformance[0].ID != regressions[0].ID {
		t.Fatal("regression disappeared from ordinary conformance selection", conformance, err)
	}
	source, err = os.ReadFile("../../" + regressions[0].Input)
	if err != nil {
		t.Fatal(err)
	}

	observe := func(ctx context.Context, data []byte) (testsupport.FailurePredicate, error) {
		if err := ctx.Err(); err != nil {
			return testsupport.FailurePredicate{}, err
		}
		parsed := parser.New(lexer.NewWithFile(string(data), "reduced.sec")).Parse()
		if parsed.HasErrors {
			return testsupport.FailurePredicate{Phase: "parser"}, nil
		}
		problems := NewAnalyzerWithDepth(AnalysisDeep).Analyze(parsed.Program)
		if len(problems) == 0 {
			return testsupport.FailurePredicate{}, nil
		}
		for _, p := range problems {
			if p.ID != diagnostics.EscapeOuterPlace || p.ProofState != diagnostics.ProofUnproven {
				return testsupport.FailurePredicate{Phase: "other-semantic-failure"}, nil
			}
		}
		return predicate, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reduced, err := testsupport.ReduceRegression(ctx, source, predicate, 100, observe)
	if err != nil {
		t.Fatal(err)
	}
	if len(reduced.Input) >= len(source) {
		t.Fatal("no practical reduction", len(source), len(reduced.Input))
	}
	if got, err := observe(ctx, reduced.Input); err != nil || got != predicate {
		t.Fatal("failure predicate changed", got, err)
	}
	t.Logf("BUG-000070: %d -> %d bytes in %d attempts (converged=%v)", len(source), len(reduced.Input), reduced.Attempts, reduced.Complete)
}

// referenceStoreCompilerObservation projects actual reference-store diagnostics
// for ordinary feature tests and historical regression evidence through one
// compiler observer, independently of their fixture/oracle metadata.
// Rules: rules/compiler/compiler_testing.md sections 19,53-54,64,70;
// rules/memory/lifetime_analysis.md sections 12-15,29.
func referenceStoreCompilerObservation(ctx context.Context, input testsupport.CompilerInvocation) (testsupport.CompilerObservation, error) {
	if err := ctx.Err(); err != nil {
		return testsupport.CompilerObservation{}, err
	}
	parsed := parser.New(lexer.NewWithFile(string(input.Source), input.CaseID+".sec")).Parse()
	if parsed.HasErrors {
		return testsupport.CompilerObservation{}, fmt.Errorf("reference-store fixture must parse: %v", parsed.Diagnostics)
	}
	depths := map[string]AnalysisDepth{"interactive": AnalysisInteractive, "standard": AnalysisStandard, "deep": AnalysisDeep}
	depth, ok := depths[input.Cell.Dimensions["analysis-depth"]]
	if !ok {
		return testsupport.CompilerObservation{}, fmt.Errorf("unsupported analysis depth in test invocation")
	}
	problems := NewAnalyzerWithDepth(depth).Analyze(parsed.Program)
	facts := make([]testsupport.CompilerFact, 0, len(problems))
	for _, problem := range problems {
		if problem.ID != diagnostics.EscapeOuterPlace || problem.ProofState != diagnostics.ProofUnproven || problem.Help == "" || problem.PreviousLine == 0 {
			return testsupport.CompilerObservation{}, fmt.Errorf("missing canonical diagnostic/help/origin: %v", problem)
		}
		facts = append(facts, testsupport.CompilerFact{Kind: "diagnostic", Value: problem.ID})
	}
	return testsupport.CompilerObservation{Completed: true, Facts: facts}, nil
}

// referenceStoreRegressionProvenance preserves BUG-000070's stable historical
// identity and replay evidence while its ordinary suite has separate case IDs.
// Rules: rules/compiler/compiler_testing.md sections 62-66,70;
// rules/memory/lifetime_analysis.md sections 12-15,29.
func referenceStoreRegressionProvenance() testsupport.Regression {
	predicate := testsupport.FailurePredicate{Phase: "sema", Contract: "rules/memory/lifetime_analysis.md §§12–15,29", Invariant: "unproven-external-reference-store"}
	return testsupport.Regression{CaseID: "sema.reference-store-lifetimes", Tracking: "BUG-000070", OriginalInput: "testdata/sema/reference_stores/invalid.sec", PreservedInput: "testdata/sema/reference_stores/invalid.sec", Configuration: "analysis=deep", Plan: "target-independent lifetime analysis", Replay: "go test ./internal/sema -run '^TestReferenceStore(Lifetimes|RegressionReduction)$'", CurrentOracle: predicate.Contract, Predicate: predicate, BeforeFix: "bug-reports/fixed/BUG-000070-cross-parameter-reference-store-lifetimes.md: disabled validation hooks accepted all eleven invalid stores", AfterFix: "TestReferenceStoreLifetimes checks eleven S1129 unproven stores and valid common-owner controls"}
}
