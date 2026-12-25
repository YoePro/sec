package sema

import (
	"context"
	"os"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// TestReferenceStoreRegressionSuite connects preserved BUG-000070 provenance,
// ordinary depth-matrix cases, real Sema observations and retirement auditing.
// Current diagnostics are the oracle; historical success/failure descriptions
// cannot certify a missing run. No repository regression is actually retired.
// Rules: rules/compiler/compiler_testing.md sections 19,53-54,60,62-66,70;
// rules/memory/lifetime_analysis.md sections 12-15,29.
func TestReferenceStoreRegressionSuite(t *testing.T) {
	metadata, err := os.Open("../../testdata/compiler_testing/reference_stores.json")
	if err != nil {
		t.Fatal(err)
	}
	defer metadata.Close()
	suite, err := testsupport.DecodeCompilerSuite(metadata)
	if err != nil {
		t.Fatal(err)
	}
	provenance := referenceStoreRegressionProvenance()
	catalog, err := testsupport.NewCorpusCatalog([]testsupport.CorpusCase{{ID: provenance.CaseID, Input: provenance.PreservedInput, Oracle: provenance.CurrentOracle, Roles: []testsupport.CorpusRole{testsupport.CorpusRegression, testsupport.CorpusConformance}, Regression: &provenance}})
	if err != nil {
		t.Fatal(err)
	}
	const obligation = "reference-store-lifetime-safety"
	request := testsupport.CompilerRegressionAudit{
		FixtureRoot: "testdata", Suite: suite, Catalog: catalog,
		Bindings: []testsupport.CompilerRegressionBinding{{RegressionID: provenance.CaseID, Obligations: []string{obligation}}},
		Obligations: []testsupport.CompilerObligation{{ID: obligation, Owner: "frontend.destruction", Rule: provenance.CurrentOracle, Bindings: []testsupport.CompilerEvidenceBinding{
			{CaseID: "sema.reference-stores.valid", RequirementID: "mandatory-lifetime-safety-at-all-depths"},
			{CaseID: "sema.reference-stores.invalid", RequirementID: "mandatory-lifetime-safety-at-all-depths"},
		}}},
	}
	selection, err := testsupport.PlanCompilerRegressionSelection(request, []string{provenance.CaseID})
	if err != nil || len(selection.Cases) != 2 {
		t.Fatal(selection, err)
	}
	selected := []string{}
	for _, c := range selection.Cases {
		if !c.Selected || len(c.Cells) != 3 {
			t.Fatal("regression selection dropped an ordinary control or analysis depth", c)
		}
		selected = append(selected, c.CaseID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	results, err := testsupport.RunCompilerSuite(ctx, os.DirFS("../../testdata"), suite, selected, referenceStoreCompilerObservation)
	if err != nil {
		t.Fatal(err)
	}
	if err := testsupport.RequireCompilerSuitePass(suite, selected, results); err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		request.Histories = append(request.Histories, testsupport.CompilerCellHistory{CellID: result.Cell.ID, Attempts: []testsupport.CompilerCaseResult{result}})
	}
	rows, err := testsupport.AuditCompilerRegressions(request)
	if err != nil || len(rows) != 1 || !rows[0].Satisfied || rows[0].Provenance != provenance || len(rows[0].Obligations[0].Cells) != 6 {
		t.Fatal(rows, err)
	}
	partial := request
	partial.Histories = request.Histories[:len(request.Histories)-1]
	missing, err := testsupport.AuditCompilerRegressions(partial)
	if err != nil || missing[0].Satisfied {
		t.Fatal("one missing depth inherited historical passing evidence", missing, err)
	}
	// Hypothetical replacement review: a named ordinary regression case counts
	// only while all the actual required cells, including controls, still pass.
	review := testsupport.RegressionRetirement{CaseID: provenance.CaseID, Reason: "hypothetical equivalent ordinary coverage", Review: "self-test only; no fixture retired", Obligations: []string{obligation}, Replacements: map[string][]string{obligation: {"sema.reference-stores.invalid"}}}
	if gaps, err := testsupport.AuditCompilerRegressionRetirement(rows[0], review, suite, request.Obligations, request.Histories); err != nil || len(gaps) != 0 {
		t.Fatal(gaps, err)
	}
	if gaps, err := testsupport.AuditCompilerRegressionRetirement(rows[0], review, suite, request.Obligations, partial.Histories); err != nil || len(gaps) != 1 || gaps[0] != obligation {
		t.Fatal("replacement name certified an uncovered depth", gaps, err)
	}
}
