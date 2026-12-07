package testsupport

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"
)

func testRegression() Regression {
	return Regression{CaseID: "regression.store-lifetime", Tracking: "BUG-000070", OriginalInput: "testdata/sema/reference_stores/invalid.sec", PreservedInput: "testdata/sema/reference_stores/invalid.sec", Configuration: "analysis=deep", Plan: "host-independent semantic-only", Replay: "go test ./internal/sema -run TestReferenceStoreLifetimes", CurrentOracle: "rules/memory/lifetime_analysis.md §§12–15,29", Predicate: FailurePredicate{"sema", "lifetime.store", "unproven-external-store"}, BeforeFix: "BUG-000070: disabled validation hooks accepted eleven stores", AfterFix: "TestReferenceStoreLifetimes requires eleven S1129 diagnostics"}
}

func TestRegressionProvenance(t *testing.T) {
	r := testRegression()
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Regression){func(r *Regression) { r.CaseID = "" }, func(r *Regression) { r.Tracking = " " }, func(r *Regression) { r.OriginalInput = "" }, func(r *Regression) { r.PreservedInput = "" }, func(r *Regression) { r.Configuration = "" }, func(r *Regression) { r.Plan = "" }, func(r *Regression) { r.Replay = "" }, func(r *Regression) { r.CurrentOracle = "" }, func(r *Regression) { r.AfterFix = "" }, func(r *Regression) { r.Predicate.Invariant = "" }, func(r *Regression) { r.BeforeFix = "" }, func(r *Regression) { r.BeforeFixUnavailable = "reason" }} {
		bad := r
		mutate(&bad)
		if bad.Validate() == nil {
			t.Fatal("accepted incomplete or contradictory provenance", bad)
		}
	}
	r.BeforeFix = ""
	r.BeforeFixUnavailable = "Defective revision is unavailable; original report retains the observed fault"
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestRegressionReductionPreservesPredicate(t *testing.T) {
	want := FailurePredicate{"sema", "ownership", "wrong-lifetime"}
	source := []byte("irrelevant\ntrigger\nnoise\n")
	original := bytes.Clone(source)
	observe := func(_ context.Context, b []byte) (FailurePredicate, error) {
		// Smaller candidates can crash or fail parsing; neither is the target defect.
		if bytes.Equal(b, []byte("noise\n")) {
			return FailurePredicate{"parser", "grammar", "unexpected-token"}, nil
		}
		found := bytes.Contains(b, []byte("trigger\n"))
		clear(b)
		if found {
			return want, nil
		}
		return FailurePredicate{}, nil
	}
	got, err := ReduceRegression(context.Background(), source, want, 50, observe)
	if err != nil || !got.Complete || !bytes.Equal(got.Input, []byte("trigger\n")) || !bytes.Equal(source, original) {
		t.Fatal(got, err)
	}
	got.Input[0] = 'X'
	if !bytes.Equal(source, original) {
		t.Fatal("result aliases original")
	}
	bounded, err := ReduceRegression(context.Background(), source, want, 1, observe)
	if err != nil || bounded.Complete || bounded.Attempts != 1 || !bytes.Equal(bounded.Input, source) {
		t.Fatal(bounded, err)
	}
	if _, err := ReduceRegression(context.Background(), []byte("noise\n"), want, 50, observe); err == nil {
		t.Fatal("unrelated original accepted")
	}
	sentinel := errors.New("observer failed")
	bad, err := ReduceRegression(context.Background(), source, want, 50, func(context.Context, []byte) (FailurePredicate, error) { return want, sentinel })
	if !errors.Is(err, sentinel) || bad.Input != nil {
		t.Fatal(bad, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReduceRegression(ctx, source, want, 50, observe); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, budget := range []int{0, 10001} {
		if _, err := ReduceRegression(context.Background(), source, want, budget, observe); err == nil {
			t.Fatal("bad budget")
		}
	}
	if _, err := ReduceRegression(nil, source, want, 50, observe); err == nil {
		t.Fatal("nil context")
	}
	if _, err := ReduceRegression(context.Background(), source, want, 50, nil); err == nil {
		t.Fatal("nil observer")
	}
}

func TestRegressionRetirementExposesGaps(t *testing.T) {
	r := RegressionRetirement{CaseID: "old", Reason: "superseded", Review: "review-1", Obligations: []string{"store", "cleanup"}, Replacements: map[string][]string{"store": {"new"}}}
	gaps, err := AuditRegressionRetirement(r)
	if err != nil || !reflect.DeepEqual(gaps, []string{"cleanup"}) {
		t.Fatal(gaps, err)
	}
	r.Replacements["cleanup"] = []string{"stronger"}
	if gaps, err := AuditRegressionRetirement(r); err != nil || len(gaps) != 0 {
		t.Fatal(gaps, err)
	}
	for _, mutate := range []func(*RegressionRetirement){func(r *RegressionRetirement) { r.Review = "" }, func(r *RegressionRetirement) { r.Obligations = []string{"store", "store"} }, func(r *RegressionRetirement) { r.Replacements = map[string][]string{"store": {"old"}} }, func(r *RegressionRetirement) { r.Replacements = map[string][]string{"unknown": {"new"}} }, func(r *RegressionRetirement) { r.Replacements = map[string][]string{"store": {"new", "new"}} }} {
		bad := r
		mutate(&bad)
		if _, err := AuditRegressionRetirement(bad); err == nil {
			t.Fatal("invalid retirement accepted")
		}
	}
}
