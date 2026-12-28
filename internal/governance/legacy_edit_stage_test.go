package governance

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyEditAllocationAndRepathRollback(t *testing.T) {
	for _, operation := range []string{"add", "repath"} {
		for _, fault := range []string{"abort", "first install", "last install", "installed validation", "unrelated input", "inventory"} {
			t.Run(operation+fault, func(t *testing.T) {
				ledger := pointStateFixture(t)
				ctx := lockTestContext(t)
				if operation == "repath" {
					publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "add", ID: "a.integration", Field: "code", Value: "old.go"})
					publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "add", ID: "b.integration", Field: "tests", Value: "old.go"})
				}
				originals := map[string]string{}
				for _, name := range []string{"index.yaml", "a.yaml", "b.yaml"} {
					originals[name] = readTestFile(t, filepath.Join(ledger, name))
				}
				request := LegacyEditRequest{Operation: operation, ID: "a.integration", Field: "remaining", Value: "Allocated only on commit", Paths: map[string]string{"old.go": "new.go"}, Now: claimTestNow}
				preview, err := PreviewWorkspaceLegacyEdit(ctx, ledger, request)
				if err != nil {
					t.Fatal(err)
				}
				lease, err := AcquireWorkspaceWrite(ctx, ledger, "legacy-rollback", preview.AffectedFiles)
				if err != nil {
					t.Fatal(err)
				}
				stage, detached, err := lease.StageLegacyEdit(ctx, request)
				if err != nil {
					_ = lease.Close()
					t.Fatal(err)
				}
				detached.Changes[0].Data[0] = '!'
				if fault == "abort" {
					if err := stage.Abort(); err != nil {
						t.Fatal(err)
					}
				} else {
					count := 0
					stage.fault = func(event, file string) error {
						if event == "after:install" {
							count++
							if (fault == "first install" && count == 1) || (fault == "last install" && count == len(preview.Changes)) {
								return errors.New("synthetic install failure")
							}
						}
						if event == "validate:installed" && fault == "installed validation" {
							return errors.New("synthetic final failure")
						}
						return nil
					}
					if fault == "unrelated input" {
						writeDiscoveryFile(t, ledger, "b.yaml", originals["b.yaml"]+"\n# noncooperating edit\n")
					}
					if fault == "inventory" {
						writeDiscoveryFile(t, ledger, "unknown.yaml", "schema_version: 2\n")
					}
					result, err := stage.Publish(ctx, PublishOptions{})
					if err == nil || result.Committed {
						t.Fatal("expected publication failure", result, err)
					}
					if !result.RolledBack && !result.RecoveryRequired {
						if err := stage.Abort(); err != nil {
							t.Fatal(err)
						}
					}
				}
				if err := lease.Close(); err != nil {
					t.Fatal(err)
				}
				for name, expected := range originals {
					if name == "b.yaml" && fault == "unrelated input" {
						expected += "\n# noncooperating edit\n"
					}
					if readTestFile(t, filepath.Join(ledger, name)) != expected {
						t.Fatal("failed transaction changed", name)
					}
				}
			})
		}
	}
}
func TestLegacyEditWriterRechecksSelectorsAndScope(t *testing.T) {
	ledger := pointStateFixture(t)
	ctx := lockTestContext(t)
	request := LegacyEditRequest{Operation: "move", ID: "a.integration", Field: "remaining", Selector: "1", Destination: "partial", Now: claimTestNow}
	preview, err := PreviewWorkspaceLegacyEdit(ctx, ledger, request)
	if err != nil {
		t.Fatal(err)
	}
	// The selected record is resolved from the current authoritative list, not
	// cached as a stale pre-lock index into an earlier source tree.
	publishPointState(t, ledger, PointChangeRequest{Operation: "remove", Target: "A-000003", Now: claimTestNow})
	lease, err := AcquireWorkspaceWrite(ctx, ledger, "legacy-selector", preview.AffectedFiles)
	if err != nil {
		t.Fatal(err)
	}
	stage, _, err := lease.StageLegacyEdit(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stage.Publish(ctx, PublishOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if pointStateRows(t, ledger)["A-000004"].state != "partial" {
		t.Fatal("used stale positional selector")
	}
	wrong, err := AcquireWorkspaceWrite(ctx, ledger, "legacy-wrong", []string{"governance/b.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = wrong.StageLegacyEdit(ctx, LegacyEditRequest{Operation: "set", ID: "a.integration", Field: "summary", Value: "x"})
	if err == nil || !strings.Contains(err.Error(), "fresh preview") {
		t.Fatal(err)
	}
	if err := wrong.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := wrong.StageLegacyEdit(ctx, request); err == nil {
		t.Fatal("closed lease accepted")
	}
}
func TestLegacyEditRepathSimultaneousAndLargeCounterFormat(t *testing.T) {
	ledger, index, _ := allocationFixture(t, strings.Repeat("9", 400), "")
	for _, value := range []string{"a.go", "b.go", "c.go"} {
		publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "add", ID: "work.integration", Field: "code", Value: value})
	}
	publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "repath", Paths: map[string]string{"a.go": "b.go", "b.go": "d.go", "c.go": "d.go"}})
	source := readTestFile(t, filepath.Join(ledger, "work.yaml"))
	if strings.Count(source, "b.go") != 1 || strings.Count(source, "d.go") != 1 || strings.Contains(source, "a.go") || strings.Contains(source, "c.go") {
		t.Fatal(source)
	}
	publishLegacyEdit(t, ledger, LegacyEditRequest{Operation: "fmt", Files: []string{"index.yaml"}})
	before, err := ParseV2Index("index.yaml", []byte(index))
	if err != nil {
		t.Fatal(err)
	}
	after, err := ParseV2Index("index.yaml", []byte(readTestFile(t, filepath.Join(ledger, "index.yaml"))))
	if err != nil {
		t.Fatal(err)
	}
	if before.data.Fragments[0].NextPointID != after.data.Fragments[0].NextPointID {
		t.Fatal("format rounded counter")
	}
}
