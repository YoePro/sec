package governance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPointAuthoringAuthorityInputsAndRollback(t *testing.T) {
	for _, mode := range []string{"active commit without archive", "archive appears", "decision changed", "bug changed", "bad bug authority", "install failure"} {
		t.Run(mode, func(t *testing.T) {
			ledger := pointStateFixture(t)
			ctx := lockTestContext(t)
			request := authorEdit("blocked_by_decisions", "[MD-010]")
			if mode == "active commit without archive" || mode == "archive appears" {
				if err := os.Remove(filepath.Join(filepath.Dir(ledger), ArchivedDecisionsPath)); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "bug changed" || mode == "bad bug authority" {
				writeDiscoveryFile(t, filepath.Dir(ledger), BugRegistryPath, "schema_version: 1\nreports:\n  - id: BUG-000001\n")
				request = authorEdit("bugs", "[BUG-000001]")
			}
			if mode == "bad bug authority" {
				writeDiscoveryFile(t, filepath.Dir(ledger), BugRegistryPath, "schema_version: 1\nreports: malformed\n")
				if _, err := PreviewWorkspacePointChange(ctx, ledger, request); err == nil || !strings.Contains(err.Error(), "invalid") {
					t.Fatal(err)
				}
				return
			}
			original := readTestFile(t, filepath.Join(ledger, "a.yaml"))
			lease, err := AcquireWorkspaceWrite(ctx, ledger, "author-edit", []string{"governance/a.yaml"})
			if err != nil {
				t.Fatal(err)
			}
			stage, _, err := lease.StagePointChange(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "archive appears":
				writeDiscoveryFile(t, filepath.Dir(ledger), ArchivedDecisionsPath, "schema_version: 1\ndecisions: []\n")
			case "decision changed":
				writeDiscoveryFile(t, filepath.Dir(ledger), ActiveDecisionsPath, readTestFile(t, filepath.Join(filepath.Dir(ledger), ActiveDecisionsPath))+"\n# external mutation\n")
			case "bug changed":
				writeDiscoveryFile(t, filepath.Dir(ledger), BugRegistryPath, "schema_version: 1\nreports: []\n")
			case "install failure":
				stage.fault = func(event, file string) error {
					if event == "after:install" {
						return errors.New("authoring install failure")
					}
					return nil
				}
			}
			result, err := stage.Publish(ctx, PublishOptions{})
			if mode == "active commit without archive" {
				if err != nil || !result.Committed {
					t.Fatal(result, err)
				}
			} else {
				if err == nil || result.Committed {
					t.Fatal("guard failed", result, err)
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
			if mode != "active commit without archive" && readTestFile(t, filepath.Join(ledger, "a.yaml")) != original {
				t.Fatal("failed authoring changed original")
			}
		})
	}
}
func TestPointShowCanonicalLegacyAndDetachedDates(t *testing.T) {
	ledger := pointStateFixture(t)
	ctx := lockTestContext(t)
	file := filepath.Join(ledger, "a.yaml")
	source := readTestFile(t, file)
	writeDiscoveryFile(t, ledger, "a.yaml", strings.Replace(source, `"2020-01-01"`, "2020-01-01", 1))
	source = readTestFile(t, file)
	for _, legacy := range []bool{false, true} {
		id := "A-000002"
		if legacy {
			id = "legacy-second"
		}
		preview, err := PreviewWorkspacePointChange(ctx, ledger, PointChangeRequest{Operation: "show", Target: id, Legacy: legacy})
		if err != nil || preview.Target != "A-000002" || preview.EffectiveTarget != "0.1.1" || preview.EffectiveReferences == nil {
			t.Fatal(preview, err)
		}
		var record map[string]any
		if err := json.Unmarshal(preview.Record, &record); err != nil || record["id"] != "A-000002" || record["created"] != "2020-01-01" {
			t.Fatal(string(preview.Record), err)
		}
		preview.Record[0] = '!'
		if readTestFile(t, file) != source {
			t.Fatal("read-only lookup changed source")
		}
	}
}
