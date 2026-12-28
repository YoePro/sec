package governance

import (
	"context"
	"reflect"
	"testing"
)

func TestMigrationPointListsRequiresCompleteActualRegistryContext(t *testing.T) {
	core := MigrationPointInput{File: "core.yaml", Source: []byte("integrations: [{id: core.example, remaining: [Core task]}]\n")}
	types := MigrationPointInput{File: "types.yaml", Source: []byte("integrations: [{id: types.example, remaining: [Types task]}]\n")}
	index := []byte(`schema_version: 1
purpose: Preserve registry context
status_values:
  implemented: Existing description
legacy_migration:
  completed: "2020-01-01"
  policy: Existing provenance
fragments:
  - path: core.yaml
    owns: Core ownership
  - path: types.yaml
    owns: Library ownership
    implementation_scope: library
`)
	first, err := PlanMigrationPointLists(context.Background(), index, []MigrationPointInput{core, types})
	if err != nil {
		t.Fatal(err)
	}
	second, err := PlanMigrationPointLists(context.Background(), index, []MigrationPointInput{types, core})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Snapshot(), second.Snapshot()) {
		t.Fatal("caller input order overrode registry order")
	}
	data := first.Snapshot()
	if data.IndexSHA256 != migrationSourceHash(index) || data.Fragments[0].File != "core.yaml" || data.Fragments[1].File != "types.yaml" {
		t.Fatal(data)
	}
	for _, inputs := range [][]MigrationPointInput{nil, {core}, {types}, {core, types, core}, {core, types, {File: "compiler.yaml", Source: core.Source}}} {
		if plan, err := PlanMigrationPointLists(context.Background(), index, inputs); err == nil || plan != nil {
			t.Fatal("incomplete/extra source set accepted", inputs, err)
		}
	}
	for _, source := range []string{
		"", "fragments: []\n", "schema_version: 2\nfragments: []\n", "schema_version: 1\nfragments: null\n",
		"schema_version: 1\nunknown: true\nfragments: []\n",
		"schema_version: 1\nfragments: [{path: core.yaml}]\n",
		"schema_version: 1\nfragments: [{path: core.yaml, owns: true}]\n",
		"schema_version: 1\nfragments: [{path: core.yaml, owns: Core, point_prefix: GUESS}]\n",
		"schema_version: 1\nfragments: [{path: core.yaml, owns: Core, implementation_scope: unknown}]\n",
		"schema_version: 1\nfragments: [{path: core.yaml, owns: Core}, {path: core.yaml, owns: Other}]\n",
		"schema_version: 1\nstatus_values: {invented: Unsupported}\nfragments: []\n",
		"schema_version: 1\nlegacy_migration: {completed: true}\nfragments: []\n",
	} {
		if plan, err := PlanMigrationPointLists(context.Background(), []byte(source), []MigrationPointInput{core}); err == nil || plan != nil {
			t.Fatal("unusable registry accepted", source, err)
		}
	}
}
