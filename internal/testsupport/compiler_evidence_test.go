package testsupport

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"
	"time"
)

func evidenceFixture(t *testing.T) (CompilerSuite, []CompilerObligation, []CompilerCellHistory) {
	t.Helper()
	suite := compilerSuiteForTest()
	suite.Cases[0].Matrix.Requirements[0].Dimensions = map[string][]string{"analysis-depth": {"interactive", "deep"}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	results, err := RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: []byte("concrete input")}}, suite, nil, func(context.Context, CompilerInvocation) (CompilerObservation, error) {
		return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "value", Value: "expected"}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	histories := []CompilerCellHistory{}
	for _, r := range results {
		histories = append(histories, CompilerCellHistory{CellID: r.Cell.ID, Attempts: []CompilerCaseResult{r}})
	}
	obligations := []CompilerObligation{{ID: "obligation", Owner: "testing.compiler-verification-v1", Rule: "rules/compiler/compiler_testing.md §9", Bindings: []CompilerEvidenceBinding{{CaseID: "case-1", RequirementID: "obligation-1"}}}}
	return suite, obligations, histories
}

func TestCompilerEvidenceGraphPreservesRequiredCells(t *testing.T) {
	suite, obligations, histories := evidenceFixture(t)
	graph, err := AuditCompilerEvidence(suite, obligations, histories)
	if err != nil || len(graph) != 1 || !graph[0].Satisfied || len(graph[0].Cells) != 2 {
		t.Fatal(graph, err)
	}
	missing, err := AuditCompilerEvidence(suite, obligations, histories[:1])
	if err != nil || missing[0].Satisfied {
		t.Fatal("missing required cell closed obligation", missing, err)
	}
	found := false
	for _, c := range missing[0].Cells {
		found = found || c.State == "not-run"
	}
	if !found {
		t.Fatal(missing)
	}
	// One case can serve several obligations without duplicate test fixtures.
	another := obligations[0]
	another.ID = "another"
	obligations = append(obligations, another)
	multiple, err := AuditCompilerEvidence(suite, obligations, histories)
	if err != nil || len(multiple) != 2 || !multiple[0].Satisfied || !multiple[1].Satisfied {
		t.Fatal(multiple, err)
	}
	slices.Reverse(obligations)
	slices.Reverse(histories)
	permuted, err := AuditCompilerEvidence(suite, obligations, histories)
	if err != nil || !reflect.DeepEqual(multiple, permuted) {
		t.Fatal("order-dependent graph", err)
	}
	histories[0].Attempts[0].Cell.Dimensions["analysis-depth"] = "mutated"
	for _, entry := range graph[0].Cells {
		if entry.Cell.Dimensions["analysis-depth"] == "mutated" {
			t.Fatal("graph aliases producer")
		}
	}
}

func TestCompilerEvidenceGraphRejectsRetryAndQuarantineClosure(t *testing.T) {
	suite, obligations, histories := evidenceFixture(t)
	failure := histories[0].Attempts[0]
	failure.State = "failed"
	failure.Detail = "deliberately wrong oracle"
	histories[0].Attempts = append([]CompilerCaseResult{failure}, histories[0].Attempts...)
	graph, err := AuditCompilerEvidence(suite, obligations, histories)
	if err != nil || graph[0].Satisfied {
		t.Fatal(graph, err)
	}
	found := false
	for _, c := range graph[0].Cells {
		if c.State == "intermittent" && c.FirstFailure == 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("retry erased original failure", graph)
	}
	suite, obligations, histories = evidenceFixture(t)
	histories[0].Quarantine = &CompilerQuarantine{Reason: "tracked defect", Owner: "compiler team", Tracking: "issue-1"}
	graph, err = AuditCompilerEvidence(suite, obligations, histories)
	if err != nil || graph[0].Satisfied {
		t.Fatal("quarantine became pass", graph, err)
	}
	histories[0].Attempts = nil
	graph, err = AuditCompilerEvidence(suite, obligations, histories)
	if err != nil || graph[0].Satisfied {
		t.Fatal("held quarantine became pass", graph, err)
	}
}

func TestCompilerEvidenceGraphNotApplicableIsNotPositiveEvidence(t *testing.T) {
	suite := compilerSuiteForTest()
	suite.Cases[0].Matrix.Plans = []MatrixPlan{{ID: "plan", Target: "target", Variant: "variant", ABI: "abi", Capabilities: map[string]bool{"facility": false}}}
	suite.Cases[0].Matrix.Requirements[0].Capabilities = []string{"facility"}
	obligations := []CompilerObligation{{ID: "obligation", Owner: "testing.compiler-verification-v1", Rule: "rules/compiler/compiler_testing.md §§46,51", Bindings: []CompilerEvidenceBinding{{"case-1", "obligation-1"}}}}
	graph, err := AuditCompilerEvidence(suite, obligations, nil)
	if err != nil || graph[0].Satisfied || graph[0].Cells[0].State != "not-applicable" {
		t.Fatal(graph, err)
	}
	delete(suite.Cases[0].Matrix.Plans[0].Capabilities, "facility")
	graph, err = AuditCompilerEvidence(suite, obligations, nil)
	if err != nil || graph[0].Cells[0].State != "blocked" || graph[0].Satisfied {
		t.Fatal(graph, err)
	}
}

func TestCompilerEvidenceGraphFailsClosed(t *testing.T) {
	for _, mutate := range []func([]CompilerObligation, []CompilerCellHistory){
		func(o []CompilerObligation, h []CompilerCellHistory) { o[0].Owner = "" }, func(o []CompilerObligation, h []CompilerCellHistory) { o[0].Bindings[0].CaseID = "missing" }, func(o []CompilerObligation, h []CompilerCellHistory) { o[0].Bindings[0].RequirementID = "missing" }, func(o []CompilerObligation, h []CompilerCellHistory) { h[0].CellID = "missing" }, func(o []CompilerObligation, h []CompilerCellHistory) { h[0].Attempts = nil }, func(o []CompilerObligation, h []CompilerCellHistory) { h[0].Attempts[0].Actual = nil }, func(o []CompilerObligation, h []CompilerCellHistory) { h[0].Attempts[0].Completed = false }, func(o []CompilerObligation, h []CompilerCellHistory) { h[0].Attempts[0].Cell.PlanID = "wrong" },
	} {
		suite, o, h := evidenceFixture(t)
		mutate(o, h)
		if graph, err := AuditCompilerEvidence(suite, o, h); err == nil || graph != nil {
			t.Fatal("partial graph admitted invalid evidence", graph, err)
		}
	}
	suite, o, h := evidenceFixture(t)
	h = append(h, h[0])
	if _, err := AuditCompilerEvidence(suite, o, h); err == nil {
		t.Fatal("later history overwrote earlier observation")
	}
	suite, o, h = evidenceFixture(t)
	changed := h[0].Attempts[0]
	changed.Source = []byte("different input")
	h[0].Attempts = append(h[0].Attempts, changed)
	if _, err := AuditCompilerEvidence(suite, o, h); err == nil {
		t.Fatal("input drift pooled into one invocation")
	}
}
