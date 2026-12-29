package governance

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestMigrationReportFullFieldRecordIdentityAndScopeAccounting(t *testing.T) {
	index, inputs, bugs := migrationBodyFixture(t)
	correction := MigrationReportCorrection{Reference: "owner-review-reference", Description: "Supplied prior source preparation", Files: []string{"compiler.yaml"}}
	request := MigrationReportRequest{RepositoryReference: "fixture-baseline", IndexSource: index, Fragments: inputs, Bugs: bugs, ApprovedCorrections: []MigrationReportCorrection{correction}}
	report, err := BuildMigrationReport(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "ready-for-review" || report.RepositoryReference != "fixture-baseline" || report.TargetVersion != "0.1.1" || report.CandidateIndexSHA256 == nil || report.Coverage.InstalledCheck || report.Coverage.PhysicalInventoryChecked || !report.Coverage.CandidateIntegrityValid || !report.Coverage.FieldRecordAccounting {
		t.Fatal(report.Coverage, report.Status)
	}
	if report.Totals.All.Before != (MigrationReportCounts{Integrations: 1, Implemented: 1, Partial: 1, Remaining: 1, Points: 3, Verifications: 3}) || !reflect.DeepEqual(&report.Totals.All.Before, report.Totals.All.After) {
		t.Fatal(report.Totals)
	}
	if report.Totals.Compiler.Before.Points != 3 || report.Totals.Library.Before.Points != 0 || report.Totals.Library.After == nil || report.Totals.Library.After.Points != 0 {
		t.Fatal("scope conflation")
	}
	file := report.Files[0]
	if file.Scope != "compiler" || file.ScopeExplicit || file.SHA256 != migrationSourceHash(inputs[0].Source) || file.Prefix != "COMP" || *file.FirstID != "COMP-000001" || *file.LastID != "COMP-000003" || file.NextPointID != "4" || *file.CandidateSchemaVersion != 2 {
		t.Fatal(file)
	}
	if len(report.Points) != 3 || report.Points[1].LegacyID == nil || *report.Points[1].LegacyID != "legacy-partial" || report.Points[1].Line == 0 {
		t.Fatal(report.Points)
	}
	owner := file.Integrations[0]
	if len(owner.Fields) != 95 || *owner.OriginalStatus != "partial" || *owner.DerivedStatus != "partial" {
		t.Fatal(owner)
	}
	fields := map[string]MigrationReportField{}
	for _, field := range owner.Fields {
		fields[field.Key] = field
		if field.Line == 0 || len(field.Records) == 0 || field.Pointer == "" || field.Mapping == "" || field.Disposition == "blocked" || field.Disposition == "mapped-unvalidated" {
			t.Fatal(field)
		}
		seen := map[string]bool{}
		for _, record := range field.Records {
			if seen[record.Pointer] || record.Line == 0 {
				t.Fatal("incomplete/ambiguous logical record accounting", field.Key, record)
			}
			seen[record.Pointer] = true
		}
	}
	if fields["summary"].Disposition != "equivalent" || fields["status"].Disposition != "derived-status" || fields["verification"].Targets[0].Path != "verifications" || len(fields["verification"].Records) != 10 {
		t.Fatal(fields["verification"])
	}
	if len(fields["rules"].Targets) != 2 || len(fields["bug_reference"].Targets) != 2 {
		t.Fatal("missing split destination accounting")
	}
	data, err := json.Marshal(report)
	if err != nil || !json.Valid(data) {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	totals := decoded["totals"].(map[string]any)["all"].(map[string]any)["before"].(map[string]any)
	if totals["points"] != float64(3) {
		t.Fatal("counts are not numeric", totals)
	}
	before := string(data)
	request.ApprovedCorrections[0].Files[0] = "changed.yaml"
	inputs[0].Source[0] = '!'
	index[0] = '!'
	after, _ := json.Marshal(report)
	if string(after) != before {
		t.Fatal("report aliases input/approval data")
	}
}
func TestMigrationReportBlockedUnknownAfterAndExactScalarValues(t *testing.T) {
	index, inputs, bugs := migrationBodyFixture(t)
	source := strings.Replace(string(inputs[0].Source), "status: partial", "status: implemented", 1)
	source = strings.Replace(source, "repository_baseline: Historical baseline", "repository_baseline: 1844674407370955161618446744073709551616", 1)
	inputs[0].Source = []byte(source)
	report, err := BuildMigrationReport(context.Background(), MigrationReportRequest{RepositoryReference: "fixture", IndexSource: index, Fragments: inputs, Bugs: bugs})
	if !errors.Is(err, ErrMigrationReportBlocked) || report == nil || report.Status != "blocked" || len(report.Diagnostics) != 2 || report.Totals.All.After != nil || report.CandidateIndexSHA256 != nil || report.Coverage.CandidateSchemaValid || report.Coverage.InstalledCheck {
		t.Fatal(report, err)
	}
	if report.Totals.All.Before.Points != 3 || len(report.Points) != 3 || !report.Coverage.FieldRecordAccounting {
		t.Fatal("blocked source accounting lost")
	}
	owner := report.Files[0].Integrations[0]
	if *owner.OriginalStatus != "implemented" || *owner.DerivedStatus != "partial" || owner.Counts.After != nil {
		t.Fatal(owner)
	}
	for _, field := range owner.Fields {
		if len(field.Targets) != 0 {
			t.Fatal("pretended partial candidate", field)
		}
		if field.Key == "repository_baseline" && field.Source.Text != "1844674407370955161618446744073709551616" {
			t.Fatal("numeric source value rounded", field.Source)
		}
		if field.Key == "status" && field.Disposition != "blocked" {
			t.Fatal("unmapped status was treated as safe", field)
		}
	}
	invalid, err := BuildMigrationReport(context.Background(), MigrationReportRequest{RepositoryReference: "fixture", IndexSource: []byte("[broken\n")})
	if !errors.Is(err, ErrMigrationReportBlocked) || invalid == nil || invalid.Coverage.InputSetComplete || len(invalid.Diagnostics) == 0 {
		t.Fatal(invalid, err)
	}
}
func TestMigrationReportCommentsOmissionsPointersAndCorrectionNoOverride(t *testing.T) {
	index := []byte("# Index comment\nschema_version: 1\nfragments: [{path: core.yaml, owns: Core}]\n")
	source := []byte("schema_version: 1\narea: core\npurpose: Source comments\nintegrations:\n  - id: core.owner\n    status: planned\n    integrated: null\n    traceability: {'topic~/with/slashes': Rule}\n    remaining:\n      # Old task annotation\n      - Task\n")
	request := MigrationReportRequest{RepositoryReference: "fixture", IndexSource: index, Fragments: []MigrationPointInput{{File: "core.yaml", Source: source}}}
	report, err := BuildMigrationReport(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Comments) != 2 {
		t.Fatal(report.Comments)
	}
	lost := false
	for _, comment := range report.Comments {
		if comment.Disposition == "not-retained-trivia" {
			lost = true
		}
		if comment.Text == "" || comment.File == "" {
			t.Fatal(comment)
		}
	}
	if !lost {
		t.Fatal("discarded comment trivia not reported")
	}
	omitted, pointer := false, false
	for _, field := range report.Files[0].Integrations[0].Fields {
		if field.Key == "integrated" {
			omitted = field.Disposition == "omitted-unknown" && field.Source.Kind == "!!null" && len(field.Targets) == 0
		}
		for _, record := range field.Records {
			if strings.Contains(record.Pointer, "topic~0~1with~1slashes") {
				pointer = true
			}
		}
	}
	if !omitted || !pointer {
		t.Fatal("omission/pointer accounting missing")
	}
	request.Fragments[0].Source = []byte(strings.Replace(string(source), "status: planned", "status: implemented", 1))
	request.ApprovedCorrections = []MigrationReportCorrection{{Reference: "claimed-approval", Description: "Cannot waive status validation", Files: []string{"core.yaml"}}}
	report, err = BuildMigrationReport(context.Background(), request)
	if !errors.Is(err, ErrMigrationReportBlocked) || report.Status != "blocked" || len(report.ApprovedCorrections) != 1 {
		t.Fatal("approval declaration bypassed validation", report, err)
	}
}
