package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func migrationBodyFixture(t *testing.T) ([]byte, []MigrationPointInput, *BugRegistry) {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("testdata", "migration", "all-fields.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return []byte("schema_version: 1\nfragments: [{path: compiler.yaml, owns: Compiler}]\n"), []MigrationPointInput{{File: "compiler.yaml", Source: source}}, parseBugRegistry([]byte("schema_version: 1\nreports: [{id: BUG-000001}]\n"))
}
func migrationConvertedOwner(t *testing.T, plan *MigrationBodyPlan) Integration {
	t.Helper()
	data := plan.Snapshot()
	index, err := ParseV2Index("index.yaml", data.Changes[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	fragment, err := ParseV2Fragment("compiler.yaml", data.Changes[1].Data, index)
	if err != nil {
		t.Fatal(err)
	}
	return fragment.Snapshot().Integrations[0]
}
func TestMigrationBodiesAll95FieldsAndHistoricalScopes(t *testing.T) {
	index, inputs, bugs := migrationBodyFixture(t)
	plan, err := PlanMigrationBodies(context.Background(), index, inputs, bugs)
	if err != nil {
		t.Fatal(err)
	}
	data := plan.Snapshot()
	if plan.Coverage() != MigrationBodiesOnly || len(data.Fields) != 95 || len(migrationBodyFields)+len(migrationCustomFields) != 95 {
		t.Fatal(len(data.Fields), len(migrationBodyFields), len(migrationCustomFields))
	}
	owner := migrationConvertedOwner(t, plan)
	if *owner.Summary != "  Exact summary: λ  " || owner.ID != "example.integration" || len(owner.Implemented) != 1 || len(owner.Partial) != 1 || len(owner.Remaining) != 1 {
		t.Fatal(owner)
	}
	if len(owner.Verifications) != 3 || *owner.Verifications[0].Command != "  actual command: λ  " || owner.Verifications[0].Result != "Actual result\nwith exact newline\n" || !reflect.DeepEqual(owner.Verifications[0], owner.Verifications[1]) || *owner.Verifications[2].Command != "" {
		t.Fatal(owner.Verifications)
	}
	for _, verification := range owner.Verifications {
		if verification.Date != nil {
			t.Fatal("invented verification date")
		}
	}
	for _, list := range [][]WorkPoint{owner.Implemented, owner.Partial, owner.Remaining} {
		for _, point := range list {
			if point.Verifications != nil || point.Created != nil || point.Completed != nil || point.ImplementedIn != nil || point.TargetVersion != nil || point.Notes != nil || point.Comments != nil {
				t.Fatal("invented point history", point)
			}
		}
	}
	if owner.Audit.Performed == nil || !*owner.Audit.Performed || owner.Audit.Date != nil || owner.Lifecycle.IntegrationConfirmed == nil || !*owner.Lifecycle.IntegrationConfirmed || owner.Lifecycle.Integrated != nil {
		t.Fatal("invented date from boolean")
	}
	if owner.Documents.Primary.RevisionDeclared == nil || *owner.Documents.Primary.RevisionDeclared {
		t.Fatal("lost explicit false")
	}
	if *owner.Documents.Primary.Path != "rules/types/types.md" || owner.Documents.Primary.Created.String() != "2020-01-01" || owner.Documents.Primary.LaterSync.Date.String() != "2020-01-03" {
		t.Fatal(owner.Documents)
	}
	if len(owner.Documents.Related) != 2 || len(owner.Documents.Canonical) != 2 || len(owner.Specification.RuleRequirements) != 1 || len(owner.Rules) != 1 || len(owner.Specification.RequiredTests) != 2 || owner.Specification.RequiredTests[0].Expectation != nil {
		t.Fatal("lost references or invented acceptance")
	}
	if len(owner.Evidence.Sections[0].Descriptions) != 2 || len(owner.Evidence.Foundations) != 3 || owner.Evidence.Foundations[1].Confirmed != nil || owner.Evidence.Foundations[0].Confirmed == nil {
		t.Fatal(owner.Evidence)
	}
	if len(owner.Notes) != 4 || len(owner.Reconciliations) != 4 || len(owner.Relationships.Integrations) != 2 || len(owner.Relationships.Dependencies) != 1 || owner.DesignDecisions.References[0].ID != "MD-001" {
		t.Fatal(owner)
	}
	if len(owner.Bugs) != 1 || owner.Bugs[0] != "BUG-000001" || len(owner.Corrections.References) != 1 || owner.Audit.Findings[0].ID != "audit-finding" {
		t.Fatal("bug/audit namespace conflation")
	}
	if len(owner.Toolchain.Tools) != 5 || len(owner.Toolchain.Directories) != 1 || len(owner.Traceability.Groups) != 1 || owner.Specification.VersionExclusions[0].ReleaseSeries != "0.1" {
		t.Fatal(owner.Toolchain, owner.Traceability)
	}
	if owner.Specification.Obligations[0].AcceptanceCriteria[0] != "Acceptance fact" || *owner.Repository.Baseline.Reference != "Historical baseline" {
		t.Fatal(owner.Specification)
	}
	again, err := PlanMigrationBodies(context.Background(), index, inputs, bugs)
	if err != nil || !reflect.DeepEqual(plan.Snapshot(), again.Snapshot()) {
		t.Fatal("nondeterministic", err)
	}
	before := plan.Snapshot()
	copy := plan.Snapshot()
	copy.Changes[0].Data[0] = '!'
	copy.Fields[0].Destinations[0] = "changed"
	copy.Fragments[0].Header.Purpose = "changed"
	inputs[0].Source[0] = '!'
	index[0] = '!'
	if !reflect.DeepEqual(before, plan.Snapshot()) {
		t.Fatal("aliases transport/source memory")
	}
}
func TestMigrationFieldTableMatchesNormative95Fields(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "governance", "governance-schema-v2.md"))
	if err != nil {
		t.Fatal(err)
	}
	section := strings.Split(strings.Split(string(source), "### 11.2 Identity, work and references")[1], "### 11.8")[0]
	seen := map[string]bool{}
	for _, line := range strings.Split(section, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) != 4 {
			continue
		}
		key := strings.TrimSpace(cells[1])
		if key == "v1 field" || strings.HasPrefix(key, "---") {
			continue
		}
		_, direct := migrationBodyFields[key]
		_, custom := migrationCustomFields[key]
		if !direct && !custom {
			t.Fatal("unmapped normative field", key)
		}
		seen[key] = true
	}
	if len(seen) != 95 || len(seen) != len(migrationBodyFields)+len(migrationCustomFields) {
		t.Fatal(len(seen), len(migrationBodyFields), len(migrationCustomFields))
	}
}
func TestMigrationBodiesRejectUnknownConflictAndUnresolvedSources(t *testing.T) {
	for name, change := range map[string]func(string) string{
		"nontext known key": func(s string) string { return strings.Replace(s, "    summary:", "    !!int summary:", 1) },
		"unknown": func(s string) string {
			return strings.Replace(s, "    area: compiler", "    invented: text\n    area: compiler", 1)
		},
		"conflicting alias": func(s string) string {
			return strings.Replace(s, "primary_rule: rules/types/types.md", "primary_rule: other.md", 1)
		},
		"status disagreement": func(s string) string { return strings.Replace(s, "status: partial", "status: implemented", 1) },
		"unknown bug":         func(s string) string { return strings.Replace(s, "BUG-000001", "BUG-000002", 1) },
		"unknown correction shape": func(s string) string {
			return strings.Replace(s, "bug_reference: [BUG-000001, correction.md]", "bug_reference: [ambiguous]", 1)
		},
		"integer baseline": func(s string) string {
			return strings.Replace(s, "repository_baseline: Historical baseline", "repository_baseline: 12345", 1)
		},
		"prose mapping": func(s string) string {
			return strings.Replace(s, "excluded: [Excluded fact]", "excluded: [{Unreviewed prose: value}]", 1)
		},
		"extra nested field": func(s string) string {
			return strings.Replace(s, "required: false, reason: Exact reason", "required: false, reason: Exact reason, invented: true", 1)
		},
		"invented verification date": func(s string) string {
			return strings.Replace(s, "        result: Historical manual result", "        result: Historical manual result\n        date: '2000-01-01'", 1)
		},
		"unquoted revision": func(s string) string {
			return strings.Replace(s, "document_revision: \"2.0\"", "document_revision: 2.0", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			index, inputs, bugs := migrationBodyFixture(t)
			inputs[0].Source = []byte(change(string(inputs[0].Source)))
			plan, err := PlanMigrationBodies(context.Background(), index, inputs, bugs)
			if err == nil || plan != nil {
				t.Fatal("unsafe partial candidate", plan, err)
			}
			var problems *MigrationConversionProblems
			if !errors.As(err, &problems) || len(problems.Problems) == 0 || problems.Problems[0].File != "compiler.yaml" {
				t.Fatal("missing actionable diagnostics", err)
			}
		})
	}
	index, inputs, _ := migrationBodyFixture(t)
	if plan, err := PlanMigrationBodies(context.Background(), index, inputs, nil); err == nil || plan != nil {
		t.Fatal("unavailable bug authority accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if plan, err := PlanMigrationBodies(ctx, index, inputs, nil); !errors.Is(err, context.Canceled) || plan != nil {
		t.Fatal(plan, err)
	}
}
