package governance

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func authorEdit(field, value string) PointChangeRequest {
	return PointChangeRequest{Operation: "edit", Target: "A-000002", Edit: &PointFieldEdit{Field: field, Value: []byte(value)}, Now: claimTestNow}
}
func TestPointAuthoringClosedFieldMatrixAndLegacy(t *testing.T) {
	ledger := pointStateFixture(t)
	ctx := lockTestContext(t)
	for _, tc := range []struct{ field, value string }{
		{"description", "\"A new obligation: with punctuation\\nand exact text\""}, {"priority", "critical"}, {"expectation", "Explicit acceptance"},
		{"rules", "[rules/one.md, rules/two.md]"}, {"code", "[internal/one.go]"}, {"tests", "[internal/one_test.go]"}, {"depends_on", "[A-000001]"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			source := readTestFile(t, filepath.Join(ledger, "a.yaml"))
			request := authorEdit(tc.field, tc.value)
			request.Target = "legacy-second"
			request.Legacy = true
			preview, err := PreviewWorkspacePointChange(ctx, ledger, request)
			if err != nil || preview.Target != "A-000002" {
				t.Fatal(preview, err)
			}
			if readTestFile(t, filepath.Join(ledger, "a.yaml")) != source {
				t.Fatal("preview changed input")
			}
			publishPointState(t, ledger, request)
			point := pointStateRows(t, ledger)["A-000002"].point
			if point.LegacyID == nil || *point.LegacyID != "legacy-second" || point.Created.String() != "2020-01-01" || point.Completed.String() != "2021-01-01" || len(point.Verifications) != 1 {
				t.Fatal(point)
			}
			unchanged, err := PreviewWorkspacePointChange(ctx, ledger, request)
			if err != nil || !unchanged.Unchanged {
				t.Fatal(unchanged, err)
			}
		})
	}
	for _, field := range []string{"id", "legacy_id", "status", "created", "completed", "implemented_in", "target_version", "verifications", "arbitrary"} {
		if _, err := PreviewWorkspacePointChange(ctx, ledger, authorEdit(field, "value")); err == nil {
			t.Fatal("reserved field writable", field)
		}
	}
	for _, request := range []PointChangeRequest{
		authorEdit("priority", "urgent"), authorEdit("description", "null"), authorEdit("description", "[]"), authorEdit("rules", "plain text"), authorEdit("rules", "[one, 123]"), authorEdit("bugs", "[MD-010]"), authorEdit("description", "one\n---\ntwo\n"),
		{Operation: "edit", Target: "A-000002", Edit: &PointFieldEdit{Field: "description", Unset: true}, Now: claimTestNow},
	} {
		if _, err := PreviewWorkspacePointChange(ctx, ledger, request); err == nil {
			t.Fatal("invalid patch accepted", request)
		}
	}
	publishPointState(t, ledger, PointChangeRequest{Operation: "edit", Target: "A-000002", Edit: &PointFieldEdit{Field: "priority", Unset: true}, Now: claimTestNow})
	if pointStateRows(t, ledger)["A-000002"].point.Priority != nil {
		t.Fatal("priority was not omitted")
	}
}
func TestPointCommentsNotesRealDatesAndOptionality(t *testing.T) {
	ledger := pointStateFixture(t)
	initial := pointStateRows(t, ledger)["A-000002"].point
	for _, integration := range []bool{false, true} {
		target := "A-000002"
		if integration {
			target = "a.integration"
		}
		comment := PointChangeRequest{Operation: "comment", Target: target, Integration: integration, Comment: &AuthoredCommentInput{Author: "Actual agent", Text: "Exact annotation:\nwith detail"}, Now: claimTestNow}
		publishPointState(t, ledger, comment)
		for _, kind := range []string{"general", "status", "verification"} {
			publishPointState(t, ledger, PointChangeRequest{Operation: "note", Target: target, Integration: integration, Note: &Note{Kind: kind, Text: "Historical context"}, Now: claimTestNow})
		}
	}
	point := pointStateRows(t, ledger)["A-000002"].point
	if len(point.Comments) != 2 || point.Comments[1].Author != "Actual agent" || point.Comments[1].Date.String() != "2026-12-28" || point.Comments[1].Text != "Exact annotation:\nwith detail" || len(point.Notes) != 4 {
		t.Fatal(point)
	}
	if !reflect.DeepEqual(point.Verifications, initial.Verifications) || point.Created.String() != initial.Created.String() || point.Completed.String() != initial.Completed.String() {
		t.Fatal("annotations changed state/evidence/events")
	}
	ctx := lockTestContext(t)
	for _, request := range []PointChangeRequest{
		{Operation: "comment", Target: "A-000002", Comment: &AuthoredCommentInput{Text: "No invented author"}, Now: claimTestNow},
		{Operation: "note", Target: "A-000002", Note: &Note{Kind: "invented", Text: "x"}, Now: claimTestNow},
		{Operation: "comment", Target: "A-000002", Comment: &AuthoredCommentInput{Author: "A", Text: "x"}, Note: &Note{Kind: "general", Text: "x"}, Now: claimTestNow},
	} {
		if _, err := PreviewWorkspacePointChange(ctx, ledger, request); err == nil {
			t.Fatal("invalid annotation accepted")
		}
	}
}
func TestPointDependenciesReferencesAndSafeRemoval(t *testing.T) {
	ledger := pointStateFixture(t)
	ctx := lockTestContext(t)
	index := readTestFile(t, filepath.Join(ledger, "index.yaml"))
	for _, value := range []string{"[A-000002]", "[A-999999]", "[A-000003]", "[A-000001, A-000001]", "[legacy-second]"} {
		if _, err := PreviewWorkspacePointChange(ctx, ledger, authorEdit("depends_on", value)); err == nil {
			t.Fatal("bad edge accepted", value)
		}
	}
	for _, value := range []string{"[MD-010]", "[MD-020]", "[]"} {
		publishPointState(t, ledger, authorEdit("blocked_by_decisions", value))
	}
	if _, err := PreviewWorkspacePointChange(ctx, ledger, authorEdit("blocked_by_decisions", "[MD-999]")); err == nil || !strings.Contains(err.Error(), "unknown decision") {
		t.Fatal(err)
	}
	if _, err := PreviewWorkspacePointChange(ctx, ledger, authorEdit("bugs", "[BUG-000001]")); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatal(err)
	}
	writeDiscoveryFile(t, filepath.Dir(ledger), BugRegistryPath, "schema_version: 1\nreports:\n  - id: BUG-000001\n    status: fixed\n")
	publishPointState(t, ledger, authorEdit("bugs", "[BUG-000001]"))
	if _, err := PreviewWorkspacePointChange(ctx, ledger, authorEdit("bugs", "[BUG-000002]")); err == nil || !strings.Contains(err.Error(), "broken bug reference") {
		t.Fatal(err)
	}
	remove := PointChangeRequest{Operation: "remove", Target: "legacy-second", Legacy: true, Now: claimTestNow}
	if _, err := PreviewWorkspacePointChange(ctx, ledger, remove); err == nil {
		t.Fatal("dangling incoming dependency permitted")
	}
	publishPointState(t, ledger, PointChangeRequest{Operation: "edit", Target: "A-000003", Edit: &PointFieldEdit{Field: "depends_on", Unset: true}, Now: claimTestNow})
	publishPointState(t, ledger, remove)
	if _, exists := pointStateRows(t, ledger)["A-000002"]; exists {
		t.Fatal("point not removed")
	}
	if readTestFile(t, filepath.Join(ledger, "index.yaml")) != index {
		t.Fatal("removal recycled/decremented origin counter")
	}
}
func TestPointCreationPreviewPriorityActualClockAndCounter(t *testing.T) {
	ledger, index, source := allocationFixture(t, "9", "library")
	priority := PriorityHigh
	expectation := "Only this user-authored expectation"
	request := allocationRequest()
	request.Priority = &priority
	request.Expectation = &expectation
	request.Clock = func() time.Time { return claimTestNow }
	preview, err := PreviewWorkspacePointAllocation(lockTestContext(t), ledger, request)
	if err != nil || preview.ID.String() != "X9-000009" || preview.Created.String() != "2026-12-28" || len(preview.Originals) != 2 {
		t.Fatal(preview, err)
	}
	assertAllocationSources(t, ledger, index, source)
	lease := allocationLease(t, ledger)
	stage, actual, err := lease.StagePointAllocation(lockTestContext(t), request)
	if err != nil {
		t.Fatal(err)
	}
	if actual.ID != preview.ID {
		t.Fatal(actual)
	}
	if _, err := stage.Publish(lockTestContext(t), PublishOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	point := pointStateRows(t, ledger)[actual.ID.String()].point
	if point.Priority == nil || *point.Priority != PriorityHigh || point.Expectation == nil || *point.Expectation != expectation || point.Created.String() != "2026-12-28" || point.Completed != nil || point.ImplementedIn != nil || point.Verifications != nil || point.Comments != nil {
		t.Fatal(point)
	}
	next, err := PreviewWorkspacePointAllocation(lockTestContext(t), ledger, request)
	if err != nil || next.ID.String() != "X9-000010" {
		t.Fatal(next, err)
	}
	invalid := Priority("urgent")
	request.Priority = &invalid
	before := readTestFile(t, filepath.Join(ledger, "index.yaml"))
	if _, err := PreviewWorkspacePointAllocation(lockTestContext(t), ledger, request); err == nil {
		t.Fatal("invalid new priority accepted")
	}
	if readTestFile(t, filepath.Join(ledger, "index.yaml")) != before {
		t.Fatal("preview consumed ID")
	}
	// A failed staged creation also cannot consume the next identity.
	lease = allocationLease(t, ledger)
	if _, _, err := lease.StagePointAllocation(lockTestContext(t), request); err == nil {
		t.Fatal("invalid staged record accepted")
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if readTestFile(t, filepath.Join(ledger, "index.yaml")) != before {
		t.Fatal("failed creation consumed ID")
	}
}
