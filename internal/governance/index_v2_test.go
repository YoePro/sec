package governance

import (
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
)

func indexFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/v2/index.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func assertModelError(t *testing.T, err error, field string) {
	t.Helper()
	var diagnostic *Diagnostic
	if !errors.As(err, &diagnostic) || diagnostic.File != "example.yaml" || diagnostic.Line < 1 || diagnostic.Field != field || diagnostic.Message == "" {
		t.Fatalf("want structured %s error, got %v", field, err)
	}
}

// TestV2IndexModel exercises every closed index object, exact optional values,
// default/explicit scopes and detached concurrent reads without filesystem claims.
// Contract: governance/governance-schema-v2.md §§2,3.1–3.2,9.
func TestV2IndexModel(t *testing.T) {
	index, err := ParseV2Index("example.yaml", []byte(indexFixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	data := index.Snapshot()
	if index.Coverage() != IndexLocal || data.SchemaVersion != SchemaV2 || data.DefaultTargetVersion.String() != "0.1.1" || data.Purpose == nil || *data.Purpose != "Example registry" {
		t.Fatalf("%+v", data)
	}
	if len(data.Fragments) != 2 || data.Fragments[0].ImplementationScope != CompilerScope || data.Fragments[0].ScopeExplicit || data.Fragments[1].ImplementationScope != LibraryScope || !data.Fragments[1].ScopeExplicit {
		t.Fatal(data.Fragments)
	}
	if data.Fragments[0].PointPrefix != "CORE" || data.Fragments[0].NextPointID.String() != "2" || data.LegacyMigration.Completed.String() != "2024-02-29" || data.StatusValues.Partial == nil {
		t.Fatalf("%+v", data)
	}
	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			copy := index.Snapshot()
			*copy.Purpose = "changed"
			*copy.StatusValues.Partial = "changed"
			*copy.LegacyMigration.Completed = Date{}
			*copy.LegacyMigration.Policy = "changed"
			copy.Fragments[0].Path = "changed.yaml"
		}()
	}
	workers.Wait()
	again := index.Snapshot()
	if *again.Purpose != "Example registry" || *again.StatusValues.Partial != "Work with a usable implemented part." || again.LegacyMigration.Completed.String() != "2024-02-29" || *again.LegacyMigration.Policy != "Preserve the original migration provenance." || again.Fragments[0].Path != "core.yaml" {
		t.Fatalf("mutable snapshots changed index: %+v", again)
	}
	minimal, err := ParseV2Index("example.yaml", []byte("schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	empty := minimal.Snapshot()
	if empty.Purpose != nil || empty.StatusValues != nil || empty.LegacyMigration != nil || empty.Fragments == nil || len(empty.Fragments) != 0 {
		t.Fatal("fabricated optional metadata or lost explicit empty list")
	}
	for _, spelling := range []string{"0x2", "+2", "!!int \"2\""} {
		if _, err := ParseV2Index("example.yaml", []byte("schema_version: "+spelling+"\ndefault_target_version: \"0.1.1\"\nfragments: []\n")); err != nil {
			t.Fatalf("valid YAML integer schema %s: %v", spelling, err)
		}
	}
}

// TestV2IndexClosedBoundaries rejects missing, unknown, null and mistyped fields
// in the index, registration, status descriptions and migration metadata.
// Contract: governance/governance-schema-v2.md §§2.1,2.3,3.1.
func TestV2IndexClosedBoundaries(t *testing.T) {
	for _, tc := range []struct{ name, old, replacement, field string }{
		{"missing version", "schema_version: 2\n", "", "schema_version"},
		{"legacy schema", "schema_version: 2", "schema_version: 1", "schema_version"},
		{"unknown index", "purpose: Example registry", "status: partial", "status"},
		{"purpose type", "purpose: Example registry", "purpose: true", "purpose"},
		{"purpose null", "purpose: Example registry", "purpose: null", "purpose"},
		{"missing target", "default_target_version: \"0.1.1\"\n", "", "default_target_version"},
		{"target type", "default_target_version: \"0.1.1\"", "default_target_version: 0.1", "default_target_version"},
		{"target grammar", "default_target_version: \"0.1.1\"", "default_target_version: \"0.1\"", "default_target_version"},
		{"target null", "default_target_version: \"0.1.1\"", "default_target_version: null", "default_target_version"},
		{"missing registrations", "fragments:", "registrations:", "registrations"},
		{"registration field", "owns: Core work", "owns: Core work\n    extra: no", "fragments[1].extra"},
		{"blank owner", "owns: Core work", "owns: \" \"", "fragments[1].owns"},
		{"missing owner", "    owns: Core work\n", "", "fragments[1].owns"},
		{"scope enum", "implementation_scope: library", "implementation_scope: shared", "fragments[2].implementation_scope"},
		{"scope null", "implementation_scope: library", "implementation_scope: null", "fragments[2].implementation_scope"},
		{"prefix grammar", "point_prefix: CORE", "point_prefix: Core", "fragments[1].point_prefix"},
		{"prefix type", "point_prefix: CORE", "point_prefix: 12", "fragments[1].point_prefix"},
		{"missing prefix", "    point_prefix: CORE\n", "", "fragments[1].point_prefix"},
		{"zero counter", "next_point_id: 2", "next_point_id: 0", "fragments[1].next_point_id"},
		{"negative counter", "next_point_id: 2", "next_point_id: -1", "fragments[1].next_point_id"},
		{"float counter", "next_point_id: 2", "next_point_id: 2.0", "fragments[1].next_point_id"},
		{"text counter", "next_point_id: 2", "next_point_id: \"2\"", "fragments[1].next_point_id"},
		{"null counter", "next_point_id: 2", "next_point_id: null", "fragments[1].next_point_id"},
		{"missing counter", "    next_point_id: 2\n", "", "fragments[1].next_point_id"},
		{"duplicate path", "path: stdlib.yaml", "path: core.yaml", "fragments[2].path"},
		{"duplicate prefix", "point_prefix: STDLIB", "point_prefix: CORE", "fragments[2].point_prefix"},
		{"unknown status", "  partial: Work with a usable implemented part.", "  other: no", "status_values.other"},
		{"status type", "  planned: Work not yet implemented.", "  planned: false", "status_values.planned"},
		{"migration extra", "  policy: Preserve the original migration provenance.", "  policy: preserved\n  history: none", "legacy_migration.history"},
		{"migration date", "completed: \"2024-02-29\"", "completed: \"2025-02-29\"", "legacy_migration.completed"},
		{"migration timestamp", "completed: \"2024-02-29\"", "completed: 2024-02-29T00:00:00Z", "legacy_migration.completed"},
		{"migration bool", "completed: \"2024-02-29\"", "completed: true", "legacy_migration.completed"},
		{"migration policy null", "policy: Preserve the original migration provenance.", "policy: null", "legacy_migration.policy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.Replace(indexFixture(t), tc.old, tc.replacement, 1)
			model, err := ParseV2Index("example.yaml", []byte(source))
			if model != nil {
				t.Fatal("partial model returned on failure")
			}
			assertModelError(t, err, tc.field)
		})
	}
}

// TestV2IndexRecordShapes checks absent optional objects versus malformed or
// meaningless records, as well as every required registration field.
// Contract: governance/governance-schema-v2.md §§2.1,2.3,3.1.
func TestV2IndexRecordShapes(t *testing.T) {
	base := "schema_version: 2\ndefault_target_version: \"0.1.1\"\n"
	for _, tc := range []struct{ name, body, field string }{
		{"missing fragments", "", "fragments"},
		{"null fragments", "fragments: null\n", "fragments"},
		{"mapping fragments", "fragments: {}\n", "fragments"},
		{"scalar registration", "fragments: [wrong]\n", "fragments[1]"},
		{"null registration", "fragments: [null]\n", "fragments[1]"},
		{"missing path", "fragments: [{owns: Example, point_prefix: CORE, next_point_id: 1}]\n", "fragments[1].path"},
		{"null path", "fragments: [{path: null, owns: Example, point_prefix: CORE, next_point_id: 1}]\n", "fragments[1].path"},
		{"null owner", "fragments: [{path: core.yaml, owns: null, point_prefix: CORE, next_point_id: 1}]\n", "fragments[1].owns"},
		{"null prefix", "fragments: [{path: core.yaml, owns: Example, point_prefix: null, next_point_id: 1}]\n", "fragments[1].point_prefix"},
		{"bool scope", "fragments: [{path: core.yaml, owns: Example, point_prefix: CORE, implementation_scope: true, next_point_id: 1}]\n", "fragments[1].implementation_scope"},
		{"bool counter", "fragments: [{path: core.yaml, owns: Example, point_prefix: CORE, next_point_id: true}]\n", "fragments[1].next_point_id"},
		{"exponent counter", "fragments: [{path: core.yaml, owns: Example, point_prefix: CORE, next_point_id: 1e3}]\n", "fragments[1].next_point_id"},
		{"explicit float counter", "fragments: [{path: core.yaml, owns: Example, point_prefix: CORE, next_point_id: !!float 2}]\n", "fragments[1].next_point_id"},
		{"sequence counter", "fragments: [{path: core.yaml, owns: Example, point_prefix: CORE, next_point_id: [1]}]\n", "fragments[1].next_point_id"},
		{"empty status record", "fragments: []\nstatus_values: {}\n", "status_values"},
		{"null status record", "fragments: []\nstatus_values: null\n", "status_values"},
		{"list status record", "fragments: []\nstatus_values: []\n", "status_values"},
		{"empty meaning", "fragments: []\nstatus_values: {planned: '  '}\n", "status_values"},
		{"null status text", "fragments: []\nstatus_values: {planned: null}\n", "status_values.planned"},
		{"empty migration", "fragments: []\nlegacy_migration: {}\n", "legacy_migration"},
		{"null migration", "fragments: []\nlegacy_migration: null\n", "legacy_migration"},
		{"list migration", "fragments: []\nlegacy_migration: []\n", "legacy_migration"},
		{"empty policy", "fragments: []\nlegacy_migration: {policy: '  '}\n", "legacy_migration"},
		{"null date", "fragments: []\nlegacy_migration: {completed: null}\n", "legacy_migration.completed"},
		{"no year zero", "fragments: []\nlegacy_migration: {completed: '0000-01-01'}\n", "legacy_migration.completed"},
		{"date grammar", "fragments: []\nlegacy_migration: {completed: '2026-1-01'}\n", "legacy_migration.completed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index, err := ParseV2Index("example.yaml", []byte(base+tc.body))
			if index != nil {
				t.Fatal("partial index returned")
			}
			assertModelError(t, err, tc.field)
		})
	}
	for _, body := range []string{
		"fragments: []\nstatus_values: {partial: 'Some work done'}\n",
		"fragments: []\nlegacy_migration: {completed: 2024-02-29}\n",
		"fragments: []\nlegacy_migration: {policy: Preserve history}\n",
		"fragments: [{path: nested/extra.YML, owns: Example, point_prefix: X1, implementation_scope: compiler, next_point_id: 1}]\n",
	} {
		if _, err := ParseV2Index("example.yaml", []byte(base+body)); err != nil {
			t.Fatal(err)
		}
	}
}
