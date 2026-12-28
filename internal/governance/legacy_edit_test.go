package governance

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func publishLegacyEdit(t *testing.T, ledger string, request LegacyEditRequest) LegacyEditPreview {
	t.Helper()
	ctx := lockTestContext(t)
	request.Now = claimTestNow
	preview, err := PreviewWorkspaceLegacyEdit(ctx, ledger, request)
	if err != nil {
		t.Fatal(request, err)
	}
	lease, err := AcquireWorkspaceWrite(ctx, ledger, "legacy-test", preview.AffectedFiles)
	if err != nil {
		t.Fatal(err)
	}
	stage, actual, err := lease.StageLegacyEdit(ctx, request)
	if err == nil && stage != nil {
		_, err = stage.Publish(ctx, PublishOptions{})
	}
	closeErr := lease.Close()
	if err != nil || closeErr != nil {
		t.Fatal(request, err, closeErr)
	}
	return actual
}
func TestLegacyEditAllocationAndInsertion(t *testing.T) {
	for _, scope := range []string{"", "library"} {
		for _, at := range []int{0, 1, 2} {
			t.Run(scope+string(rune('0'+at)), func(t *testing.T) {
				ledger, _, _ := allocationFixture(t, "1", scope)
				publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "add", ID: "work.integration", Field: "remaining", Value: "First"})
				original := readTestFile(t, filepath.Join(ledger, "index.yaml"))
				request := LegacyEditRequest{Operation: "add", ID: "work.integration", Field: "remaining", Value: "Second", Position: at, Now: claimTestNow}
				preview, err := PreviewWorkspaceLegacyEdit(lockTestContext(t), ledger, request)
				if err != nil || len(preview.Changes) != 2 {
					t.Fatal(preview, err)
				}
				if readTestFile(t, filepath.Join(ledger, "index.yaml")) != original {
					t.Fatal("preview consumed ID")
				}
				preview.Changes[0].Data[0] = '!'
				publishLegacyEdit(t, ledger, request)
				rows := pointStateRows(t, ledger)
				if len(rows) != 2 || rows["X9-000002"].point.Description != "Second" {
					t.Fatal(rows)
				}
				d, err := DiscoverV2Workspace(lockTestContext(t), ledger)
				if err != nil {
					t.Fatal(err)
				}
				var workSource []byte
				for _, source := range d.data.Fragments {
					if source.Registration.Path == "work.yaml" {
						workSource = source.Source
					}
				}
				fragment, err := ParseV2Fragment("work.yaml", workSource, &Index{data: d.data.Index})
				if err != nil {
					t.Fatal(err)
				}
				// Select the registered file independently of discovery sorting.
				points := fragment.Snapshot().Integrations[0].Remaining
				pos := at - 1
				if at == 0 {
					pos = 1
				}
				if points[pos].ID.String() != "X9-000002" {
					t.Fatal(points)
				}
			})
		}
	}
}
func TestLegacyEditReferenceProseEvidenceAndStates(t *testing.T) {
	ledger := pointStateFixture(t)
	before := pointStateRows(t, ledger)
	index := readTestFile(t, filepath.Join(ledger, "index.yaml"))
	for _, field := range []string{"summary", "area", "name", "feature"} {
		publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "set", ID: "a.integration", Field: field, Value: "Exact text: true 2020-01-01"})
	}
	for _, request := range []LegacyEditRequest{
		{Operation: "add", ID: "a.integration", Field: "rules", Value: "old.go"},
		{Operation: "add", ID: "a.integration", Field: "rules", Value: "rules/first.md", Position: 1},
		{Operation: "move", ID: "a.integration", Field: "rules", Selector: "old.go", Destination: "code"},
		{Operation: "remove", ID: "a.integration", Field: "rules", Selector: "1"},
		{Operation: "verify", ID: "a.integration", Field: "not executed", Value: "Actual failed check"},
		{Operation: "verify", ID: "a.integration", Value: "Actual manual check"},
		{Operation: "move", ID: "a.integration", Field: "partial", Selector: "A-000002", Destination: "remaining"},
		{Operation: "move", ID: "a.integration", Field: "remaining", Selector: "Exact text: keep unchanged", Destination: "partial"},
		{Operation: "remove", ID: "a.integration", Field: "remaining", Selector: "A-000004"},
	} {
		publishLegacyEdit(t, ledger, request)
	}
	after := pointStateRows(t, ledger)
	if !reflect.DeepEqual(before["A-000002"].point, after["A-000002"].point) || after["A-000002"].state != "partial" {
		t.Fatal("history changed")
	}
	if _, found := after["A-000004"]; found {
		t.Fatal("remove failed")
	}
	if readTestFile(t, filepath.Join(ledger, "index.yaml")) != index {
		t.Fatal("non-allocation changed counter")
	}
	source := readTestFile(t, filepath.Join(ledger, "a.yaml"))
	if !strings.Contains(source, "# Keep this attached comment") || !strings.Contains(source, "date: \""+claimTestNow.Format("2006-01-02")+"\"") {
		t.Fatal(source)
	}
}
func TestLegacyEditRejectsBypassesWithoutWrites(t *testing.T) {
	for _, request := range []LegacyEditRequest{
		{Operation: "set", ID: "a.integration", Field: "status", Value: "implemented"},
		{Operation: "set", ID: "a.integration", Field: "id", Value: "new"},
		{Operation: "set", ID: "a.integration", Field: "completed", Value: "2000-01-01"},
		{Operation: "add", ID: "a.integration", Field: "implemented", Value: "fake completion"},
		{Operation: "add", ID: "a.integration", Field: "remaining", Value: "new", Position: -1},
		{Operation: "add", ID: "a.integration", Field: "remaining", Value: "new", Position: 99},
		{Operation: "remove", ID: "a.integration", Field: "partial", Selector: "A-000002"},
		{Operation: "remove", ID: "a.integration", Field: "remaining", Selector: "99"},
		{Operation: "move", ID: "a.integration", Field: "remaining", Selector: "1", Destination: "implemented"},
		{Operation: "verify", ID: "a.integration", Value: ""},
		{Operation: "set", ID: "A-000002", Field: "summary", Value: "point mistaken for integration"},
		{Operation: "new", ID: "new.integration", Fragment: "a.yaml", Summary: "x", Status: "implemented"},
		{Operation: "new", ID: "a.integration", Fragment: "a.yaml", Summary: "x", Status: "planned"},
		{Operation: "new", ID: "new.integration", Fragment: "missing.yaml", Summary: "x", Status: "planned"},
		{Operation: "fmt", Files: []string{"../outside.yaml"}},
		{Operation: "fmt", Files: []string{"unregistered.yaml"}},
		{Operation: "repath", Paths: map[string]string{"absent": "elsewhere"}},
	} {
		t.Run(request.Operation+request.Field+request.Selector+request.Fragment, func(t *testing.T) {
			ledger := pointStateFixture(t)
			a := readTestFile(t, filepath.Join(ledger, "a.yaml"))
			index := readTestFile(t, filepath.Join(ledger, "index.yaml"))
			request.Now = claimTestNow
			if _, err := PreviewWorkspaceLegacyEdit(lockTestContext(t), ledger, request); err == nil {
				t.Fatal("accepted", request)
			}
			if readTestFile(t, filepath.Join(ledger, "a.yaml")) != a || readTestFile(t, filepath.Join(ledger, "index.yaml")) != index {
				t.Fatal("failed preview wrote data")
			}
		})
	}
}
func TestLegacyEditNewRepathFormatAndDefault(t *testing.T) {
	ledger := pointStateFixture(t)
	index := readTestFile(t, filepath.Join(ledger, "index.yaml"))
	publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "new", ID: "new.integration", Fragment: "b.yaml", Summary: "Empty library owner", Status: "planned"})
	// Prose, verification, identity and metadata are deliberately not path fields.
	publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "set", ID: "a.integration", Field: "summary", Value: "old.go"})
	publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "add", ID: "a.integration", Field: "code", Value: "old.go"})
	publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "add", ID: "a.integration", Field: "code", Value: "new.go"})
	publishPointState(t, ledger, PointChangeRequest{Operation: "edit", Target: "A-000004", Now: claimTestNow, Edit: &PointFieldEdit{Field: "tests", Value: []byte("[old.go]")}})
	publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "repath", Paths: map[string]string{"old.go": "new.go"}})
	source := readTestFile(t, filepath.Join(ledger, "a.yaml"))
	if !strings.Contains(source, "summary: old.go") || strings.Count(source, "new.go") != 2 {
		t.Fatal(source)
	}
	// Formatting covers a complete set, preserves semantic facts and is idempotent.
	publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "fmt"})
	preview, err := PreviewWorkspaceLegacyEdit(lockTestContext(t), ledger, LegacyEditRequest{Operation: "fmt"})
	if err != nil || len(preview.Changes) != 0 {
		t.Fatal(preview, err)
	}
	if readTestFile(t, filepath.Join(ledger, "index.yaml")) == "" {
		t.Fatal("lost index")
	}
	// Formatting may change bytes, but cannot change counters or schema.
	d, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	old, err := ParseV2Index("index.yaml", []byte(index))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.data.Index, old.Snapshot()) {
		t.Fatal("index values changed")
	}
	before := pointStateRows(t, ledger)
	publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "set", ID: "a.integration", Field: "target_version", Value: "0.3.0+build"})
	after := pointStateRows(t, ledger)
	for id, row := range before {
		if row.point.TargetVersion != nil && after[id].point.TargetVersion.String() != row.point.TargetVersion.String() {
			t.Fatal("authored target lost")
		}
	}
}
