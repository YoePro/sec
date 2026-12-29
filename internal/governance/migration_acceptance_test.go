package governance

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"gopkg.in/yaml.v3"
)

// Independently compares each original state member and verification record;
// equal totals or a converter-generated expected document are insufficient.
func compareMigrationHistoricalRecords(t *testing.T, before, after []byte) {
	t.Helper()
	var originalDoc, currentDoc yaml.Node
	if err := yaml.Unmarshal(before, &originalDoc); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(after, &currentDoc); err != nil {
		t.Fatal(err)
	}
	fields := func(node *yaml.Node) map[string]*yaml.Node {
		result := map[string]*yaml.Node{}
		for i := 0; i < len(node.Content); i += 2 {
			result[node.Content[i].Value] = node.Content[i+1]
		}
		return result
	}
	original := fields(originalDoc.Content[0])["integrations"].Content
	current := fields(currentDoc.Content[0])["integrations"].Content
	if len(original) != len(current) {
		t.Fatal("integration count changed")
	}
	for i, node := range original {
		owner, converted := fields(node), fields(current[i])
		if owner["id"].Value != converted["id"].Value {
			t.Fatal("owner order/identity changed")
		}

		for _, state := range []string{"implemented", "partial", "remaining"} {
			source := owner[state]
			target := converted[state]
			if target == nil || target.Kind != yaml.SequenceNode {
				t.Fatal("missing explicit state", state)
			}
			count := 0
			if source != nil {
				count = len(source.Content)
			}
			if len(target.Content) != count {
				t.Fatal("state membership changed", state)
			}
			for j := 0; j < count; j++ {
				item := source.Content[j]
				expected := item.Value
				legacy, expectation := "", ""
				if item.Kind == yaml.MappingNode {
					var record map[string]string
					if err := item.Decode(&record); err != nil {
						t.Fatal(err)
					}
					expected = record["description"]
					if expected == "" {
						expected = record["expectation"]
					}
					expectation, legacy = record["expectation"], record["id"]
				}
				result := fields(target.Content[j])
				if result["description"].Value != expected {
					t.Fatal("task text changed", state, j)
				}
				if legacy != "" && (result["legacy_id"] == nil || result["legacy_id"].Value != legacy) {
					t.Fatal("lost legacy identity")
				}
				if expectation != "" && (result["expectation"] == nil || result["expectation"].Value != expectation) {
					t.Fatal("lost authored expectation")
				}
				for _, field := range []string{"verifications", "created", "completed", "implemented_in", "comments"} {
					if result[field] != nil {
						t.Fatal("invented point history", field)
					}
				}
			}
		}
		source := owner["verification"]
		target := converted["verifications"]
		if source == nil {
			if target != nil {
				t.Fatal("invented historical verification")
			}
			continue
		}
		if target == nil || len(source.Content) != len(target.Content) {
			t.Fatal("lost verification")
		}
		for j, record := range source.Content {
			var expected, actual map[string]string
			if err := record.Decode(&expected); err != nil {
				t.Fatal(err)
			}
			if err := target.Content[j].Decode(&actual); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(expected, actual) {
				t.Fatal("verification content/order/scope changed")
			}
		}
	}
}

func TestMigrationAcceptanceAll95FieldsInstalledAndReproducible(t *testing.T) {
	index, inputs, _ := migrationBodyFixture(t)
	ledger := filepath.Join(t.TempDir(), "governance")
	writeDiscoveryFile(t, ledger, "index.yaml", string(index))
	writeDiscoveryFile(t, ledger, "compiler.yaml", string(inputs[0].Source))
	writeDiscoveryFile(t, filepath.Dir(ledger), BugRegistryPath, "schema_version: 1\nreports: [{id: BUG-000001}]\n")
	lease, stage, preview := stageMigrationFixture(t, ledger)
	if len(preview.Report.Files[0].Integrations[0].Fields) != 95 {
		t.Fatal("incomplete source accounting")
	}
	result, err := stage.Publish(lockTestContext(t), PublishOptions{})
	if err != nil || !result.Committed {
		t.Fatal(result, err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	installed := []byte(readTestFile(t, filepath.Join(ledger, "compiler.yaml")))
	compareMigrationHistoricalRecords(t, inputs[0].Source, installed)
	// The separate all95 typed assertions test every destination family; here
	// each installed document must also match the complete reviewed candidate.
	for _, change := range preview.Changes {
		actual := []byte(readTestFile(t, filepath.Join(filepath.Dir(ledger), filepath.FromSlash(change.Path))))
		if !reflect.DeepEqual(actual, change.Data) {
			t.Fatal("installed bytes differ from reviewed conversion", change.Path)
		}
	}
	again, err := PreviewWorkspaceMigration(lockTestContext(t), ledger, "fixture")
	if err != nil || !again.Unchanged {
		t.Fatal(again, err)
	}
}

// Real-workspace acceptance is intentionally a read-only diagnostic rehearsal,
// not successful production migration. Independently tally every source list and
// verification, compare every owner and every source-to-ID location, and retain
// all source-review blockers. V2-10 owns actual cutover/semantic owner acceptance.
func TestMigrationAcceptanceCurrentWorkspaceReadOnly(t *testing.T) {
	ledger := os.Getenv("SEC_GOVERNANCE_REHEARSAL")
	if ledger == "" {
		t.Skip("set SEC_GOVERNANCE_REHEARSAL for explicit read-only acceptance rehearsal")
	}
	ctx := lockTestContext(t)
	report, reportErr := ReadWorkspaceMigrationReport(ctx, ledger, "read-only-rehearsal")
	if report == nil {
		t.Fatal(reportErr)
	}
	total := MigrationReportCounts{}
	pointLocations := map[string]bool{}
	for _, point := range report.Points {
		key := point.File + "/" + point.IntegrationID + "/" + point.State + "/" + strconv.Itoa(point.Position)
		if pointLocations[key] {
			t.Fatal("duplicate source-to-ID location")
		}
		pointLocations[key] = true
	}
	sourceCount := 0
	for _, file := range report.Files {
		source := []byte(readTestFile(t, filepath.Join(ledger, filepath.FromSlash(file.File))))
		if migrationSourceHash(source) != file.SHA256 {
			t.Fatal("report snapshot does not match actual source")
		}
		var document struct {
			Integrations []struct {
				ID           string      `yaml:"id"`
				Implemented  []yaml.Node `yaml:"implemented"`
				Partial      []yaml.Node `yaml:"partial"`
				Remaining    []yaml.Node `yaml:"remaining"`
				Verification []yaml.Node `yaml:"verification"`
			} `yaml:"integrations"`
		}
		if err := yaml.Unmarshal(source, &document); err != nil {
			t.Fatal(err)
		}
		if len(document.Integrations) != len(file.Integrations) {
			t.Fatal("report owner count mismatch")
		}
		for i, owner := range document.Integrations {
			counts := MigrationReportCounts{Integrations: 1, Implemented: len(owner.Implemented), Partial: len(owner.Partial), Remaining: len(owner.Remaining), Verifications: len(owner.Verification)}
			counts.Points = counts.Implemented + counts.Partial + counts.Remaining
			if owner.ID != file.Integrations[i].ID || counts != file.Integrations[i].Counts.Before {
				t.Fatal("report source counts differ", file.File, owner.ID)
			}
			total.Integrations++
			total.Implemented += counts.Implemented
			total.Partial += counts.Partial
			total.Remaining += counts.Remaining
			total.Points += counts.Points
			total.Verifications += counts.Verifications
			for state, count := range map[string]int{"implemented": counts.Implemented, "partial": counts.Partial, "remaining": counts.Remaining} {
				for j := 1; j <= count; j++ {
					key := file.File + "/" + owner.ID + "/" + state + "/" + strconv.Itoa(j)
					if !pointLocations[key] {
						t.Fatal("source point has no report identity", file.File, owner.ID, state, j)
					}
					sourceCount++
				}
			}
		}
	}
	if total != report.Totals.All.Before || sourceCount != len(report.Points) {
		t.Fatal("report totals or identity coverage differ", total)
	}
	if report.Coverage.InstalledCheck {
		t.Fatal("read-only rehearsal claimed installed migration")
	}
	if reportErr != nil && report.Status != "blocked" {
		t.Fatal(reportErr)
	}
	if reportErr != nil && (report.Totals.All.After != nil || len(report.Diagnostics) == 0) {
		t.Fatal("blocked migration falsely accepted")
	}
	t.Logf("Independent actual-source comparison: %d files, %d owners, %d points, %d historical verifications; %d source-review diagnostics, status %s; installed=false. No writes or production acceptance.", len(report.Files), total.Integrations, total.Points, total.Verifications, len(report.Diagnostics), report.Status)
}
