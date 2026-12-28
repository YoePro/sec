package governance

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func pointStateFixture(t *testing.T) string {
	t.Helper()
	ledger := blockerDiskFixture(t)
	writeDiscoveryFile(t, ledger, "a.yaml", `schema_version: 2
area: example
purpose: State changes and evidence
integrations:
  - id: a.integration
    verifications:
      - result: Historical integration check
    implemented:
      - id: A-000001
        description: Historical completion without evidence
    partial:
      # Keep this attached comment with the point.
      - id: A-000002
        legacy_id: legacy-second
        description: "Exact text: keep unchanged"
        created: "2020-01-01"
        completed: "2021-01-01"
        implemented_in: "0.1.0"
        target_version: "0.1.1"
        expectation: Keep actual expectation
        notes:
          - kind: general
            text: Keep history
        comments:
          - date: "2020-01-02"
            author: Original author
            text: Keep the original annotation
        verifications:
          - result: Historical failure
    remaining:
      - id: A-000003
        description: Dependant work
        depends_on: [A-000002]
      - id: A-000004
        description: Independent remaining work
`)
	return ledger
}
func pointStateRows(t *testing.T, ledger string) map[string]readinessPoint {
	t.Helper()
	d, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	q, err := FilterWorkspaceVersions(lockTestContext(t), d, VersionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return readinessPoints(q)
}
func publishPointState(t *testing.T, ledger string, request PointChangeRequest) PointChangePreview {
	t.Helper()
	ctx := lockTestContext(t)
	preview, err := PreviewWorkspacePointChange(ctx, ledger, request)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := AcquireWorkspaceWrite(ctx, ledger, "point-test", []string{"governance/" + preview.File})
	if err != nil {
		t.Fatal(err)
	}
	stage, preview, err := lease.StagePointChange(ctx, request)
	if err == nil && stage != nil {
		_, err = stage.Publish(ctx, PublishOptions{})
	}
	if closeErr := lease.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	return preview
}
func TestPointStateEveryTransitionAndHistoricalNoOp(t *testing.T) {
	for _, id := range []string{"A-000001", "A-000002", "A-000004"} {
		for operation, target := range map[string]string{"mark-done": "implemented", "mark-partial": "partial", "reopen": "remaining"} {
			t.Run(id+operation, func(t *testing.T) {
				ledger := pointStateFixture(t)
				before := pointStateRows(t, ledger)
				index := readTestFile(t, filepath.Join(ledger, "index.yaml"))
				source := readTestFile(t, filepath.Join(ledger, "a.yaml"))
				request := PointChangeRequest{Operation: operation, Target: id, Now: claimTestNow}
				if operation == "mark-done" && before[id].state != "implemented" {
					request.Successful = true
					request.Evidence = &VerificationInput{Result: "PASS: manually checked the point"}
				}
				preview, err := PreviewWorkspacePointChange(lockTestContext(t), ledger, request)
				if err != nil {
					t.Fatal(err)
				}
				if readTestFile(t, filepath.Join(ledger, "a.yaml")) != source {
					t.Fatal("preview wrote source")
				}
				preview = publishPointState(t, ledger, request)
				after := pointStateRows(t, ledger)
				if after[id].state != target || preview.Unchanged != (before[id].state == target) {
					t.Fatal(preview, after[id])
				}
				want := before[id].point
				if request.Evidence != nil {
					date := Date{text: claimTestNow.Format("2006-01-02")}
					want.Completed = &date
					want.Verifications = append(want.Verifications, Verification{Result: request.Evidence.Result, Date: &date})
				}
				if !reflect.DeepEqual(after[id].point, want) {
					t.Fatal("identity/history or evidence changed", after[id].point, want)
				}
				for key, point := range before {
					if key != id && !reflect.DeepEqual(point, after[key]) {
						t.Fatal("unrelated point changed", key)
					}
				}
				if readTestFile(t, filepath.Join(ledger, "index.yaml")) != index {
					t.Fatal("counter/index changed")
				}
				if id == "A-000002" && !strings.Contains(readTestFile(t, filepath.Join(ledger, "a.yaml")), "Keep this attached comment") {
					t.Fatal("point comment lost")
				}
			})
		}
	}
}
func TestPointEvidenceScopeFailureAndReopenedCompletion(t *testing.T) {
	ledger := pointStateFixture(t)
	ctx := lockTestContext(t)
	before := pointStateRows(t, ledger)["A-000002"].point
	// Record failures as actual history; they never complete a point automatically.
	failed := publishPointState(t, ledger, PointChangeRequest{Operation: "verify", Target: "A-000002", Evidence: &VerificationInput{Result: "FAIL: check found a defect"}, Now: claimTestNow})
	if failed.Verification.Date != "2026-12-28" || failed.Verification.Command != nil || pointStateRows(t, ledger)["A-000002"].state != "partial" {
		t.Fatal(failed)
	}
	publishPointState(t, ledger, PointChangeRequest{Operation: "verify", Integration: true, Target: "a.integration", Evidence: &VerificationInput{Result: "PASS: integration check"}, Now: claimTestNow})
	if len(pointStateRows(t, ledger)["A-000002"].point.Verifications) != len(before.Verifications)+1 {
		t.Fatal("integration evidence copied to points")
	}
	invalid := []PointChangeRequest{
		{Operation: "mark-done", Target: "A-000002"},
		{Operation: "mark-done", Target: "A-000002", Successful: true},
		{Operation: "mark-done", Target: "A-000002", Evidence: &VerificationInput{Result: "FAIL: not successful"}},
		{Operation: "mark-done", Target: "A-000002", Evidence: &VerificationInput{Result: " "}, Successful: true},
		{Operation: "verify", Target: "A-000002"},
		{Operation: "verify", Target: "A-000002", Evidence: &VerificationInput{Result: "actual"}, Successful: true},
		{Operation: "verify", Target: "A-000002", Evidence: &VerificationInput{Command: new(string), Result: "actual"}},
		{Operation: "reopen", Target: "A-000002", Evidence: &VerificationInput{Result: "ignored"}},
		{Operation: "mark-done", Integration: true, Target: "a.integration", Evidence: &VerificationInput{Result: "actual"}, Successful: true},
	}
	for _, request := range invalid {
		request.Now = claimTestNow
		if _, err := PreviewWorkspacePointChange(ctx, ledger, request); err == nil {
			t.Fatal("missing/failed/unscoped evidence accepted", request)
		}
	}
	publishPointState(t, ledger, PointChangeRequest{Operation: "mark-done", Target: "A-000002", Evidence: &VerificationInput{Result: "PASS: fresh point check"}, Successful: true, Now: claimTestNow})
	publishPointState(t, ledger, PointChangeRequest{Operation: "reopen", Target: "A-000002", Now: claimTestNow})
	if _, err := PreviewWorkspacePointChange(ctx, ledger, PointChangeRequest{Operation: "mark-done", Target: "A-000002", Successful: true, Now: claimTestNow}); err == nil {
		t.Fatal("old same-day evidence completed a reopened point")
	}
	if got := pointStateRows(t, ledger)["A-000002"].point; got.Completed == nil || got.Completed.String() != "2026-12-28" || len(got.Verifications) != 3 {
		t.Fatal("history erased by reopen", got)
	}
	command := "go test ./example -count=1"
	recorded := publishPointState(t, ledger, PointChangeRequest{Operation: "verify", Target: "legacy-second", Legacy: true, Evidence: &VerificationInput{Command: &command, Result: "Actual result\nincluding detail"}, Now: claimTestNow.Add(24 * time.Hour)})
	if recorded.Target != "A-000002" || recorded.Verification.Date != "2026-12-29" || *recorded.Verification.Command != command {
		t.Fatal(recorded)
	}
	if _, err := PreviewWorkspacePointChange(ctx, ledger, PointChangeRequest{Operation: "reopen", Target: "legacy-second", Now: claimTestNow}); err == nil {
		t.Fatal("implicit legacy fallback")
	}
	if _, err := PreviewWorkspacePointChange(ctx, ledger, PointChangeRequest{Operation: "reopen", Target: "A-000002"}); err == nil {
		t.Fatal("zero clock accepted")
	}
	// Source bytes still parse through the ordinary global validator after every mutation.
	if _, err := CheckV2Workspace(ctx, ledger); err != nil {
		t.Fatal(err)
	}
}
