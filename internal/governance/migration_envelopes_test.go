package governance

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const migrationEnvelopeIndex = `schema_version: 1
purpose: "  Exact purpose: λ  "
status_values:
  implemented: Historical implemented description
  partial: Historical partial description
legacy_migration:
  completed: "2020-01-02"
  policy: Exact historical provenance
fragments:
  - path: core.yaml
    owns: Core ownership
  - path: types.yaml
    owns: Explicit compiler ownership
    implementation_scope: compiler
  - path: stdlib.yaml
    owns: Library ownership
    implementation_scope: library
`

func migrationEnvelopeFixture() ([]byte, []MigrationPointInput) {
	return []byte(migrationEnvelopeIndex), []MigrationPointInput{
		{File: "stdlib.yaml", Source: []byte("area: stdlib\npurpose: Library purpose\nintegrations: [{id: library.example, remaining: [Library task]}]\n")},
		{File: "core.yaml", Source: []byte("schema_version: 1\narea: core\npurpose: 'Exact area purpose: λ'\nintegrations: [{id: core.example, summary: Original summary, implemented: [Complete], partial: [{id: old-partial, description: Partial}], remaining: [Remaining]}]\n")},
		{File: "types.yaml", Source: []byte("schema_version: 1\narea: types\npurpose: Empty origin\nintegrations: []\n")},
	}
}
func migrationBodyForTest(t *testing.T, owners []MigrationIntegrationPoints) []byte {
	t.Helper()
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, owner := range owners {
		node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setPointText(node, "id", owner.ID, false)
		for _, group := range []struct {
			name   string
			points []WorkPoint
		}{{"implemented", owner.Implemented}, {"partial", owner.Partial}, {"remaining", owner.Remaining}} {
			items := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			for _, point := range group.points {
				item := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				setPointText(item, "id", point.ID.String(), false)
				setPointText(item, "description", point.Description, false)
				if point.LegacyID != nil {
					setPointText(item, "legacy_id", *point.LegacyID, false)
				}
				if point.Expectation != nil {
					setPointText(item, "expectation", *point.Expectation, false)
				}
				items.Content = append(items.Content, item)
			}
			replacePointField(node, group.name, items)
		}
		list.Content = append(list.Content, node)
	}
	replacePointField(root, "integrations", list)
	source, err := encodeYAMLDocument(root)
	if err != nil {
		t.Fatal(err)
	}
	return source
}
func migrationEnvelopeFragments(t *testing.T, plan *MigrationEnvelopePlan) []MigrationPointInput {
	t.Helper()
	fragments := []MigrationPointInput{}
	for _, fragment := range plan.points.data.Fragments {
		body := migrationBodyForTest(t, fragment.Integrations)
		// Deliberately supply a real converted metadata field for the source that
		// has one; assembly validates its closed shape without pretending to audit
		// the complete v1-to-v2 metadata mapping.
		if fragment.File == "core.yaml" {
			doc, err := ParseYAML(fragment.File, body)
			if err != nil {
				t.Fatal(err)
			}
			setPointText(mappingNodeValue(doc.Root, "integrations").Content[0], "summary", "Original summary", false)
			body, err = encodeYAMLDocument(doc.Root)
			if err != nil {
				t.Fatal(err)
			}
		}
		source, err := plan.RenderFragment(context.Background(), fragment.File, body)
		if err != nil {
			t.Fatal(err)
		}
		fragments = append(fragments, MigrationPointInput{File: fragment.File, Source: source})
	}
	return fragments
}
func TestMigrationEnvelopesPreserveRegistryAndVersions(t *testing.T) {
	index, inputs := migrationEnvelopeFixture()
	plan, err := PlanMigrationEnvelopes(context.Background(), index, inputs)
	if err != nil {
		t.Fatal(err)
	}
	data := plan.Snapshot()
	if plan.Coverage() != MigrationEnvelopesOnly || data.OriginalIndexSHA256 != migrationSourceHash(index) || data.Index.SchemaVersion != SchemaV2 || data.Index.DefaultTargetVersion.String() != "0.1.1" {
		t.Fatal(data)
	}
	if data.Index.Purpose == nil || *data.Index.Purpose != "  Exact purpose: λ  " || data.Index.LegacyMigration.Completed.String() != "2020-01-02" || *data.Index.LegacyMigration.Policy != "Exact historical provenance" {
		t.Fatal(data.Index)
	}
	if data.Index.StatusValues.Planned != nil || *data.Index.StatusValues.Implemented != "Historical implemented description" {
		t.Fatal("status descriptions changed")
	}
	for i, expected := range []struct {
		file, prefix, next string
		scope              ImplementationScope
		explicit           bool
	}{{"core.yaml", "CORE", "4", CompilerScope, false}, {"types.yaml", "TYPE", "1", CompilerScope, true}, {"stdlib.yaml", "STDLIB", "2", LibraryScope, true}} {
		actual := data.Index.Fragments[i]
		if actual.Path != expected.file || actual.PointPrefix != expected.prefix || actual.NextPointID.String() != expected.next || actual.ImplementationScope != expected.scope || actual.ScopeExplicit != expected.explicit {
			t.Fatal(actual)
		}
		header := data.Fragments[i].Header
		if header.SchemaVersion != SchemaV2 || header.SchemaInherited || header.TargetVersion != nil || header.EffectiveTargetVersion.String() != "0.1.1" {
			t.Fatal(header)
		}
	}
	if data.Fragments[0].Header.Purpose != "Exact area purpose: λ" || data.Fragments[1].Header.IntegrationCount != 0 {
		t.Fatal(data.Fragments)
	}
	parsed, err := ParseV2Index("index.yaml", data.IndexSource)
	if err != nil || !reflect.DeepEqual(parsed.Snapshot(), data.Index) {
		t.Fatal(parsed, err)
	}
	sources := migrationEnvelopeFragments(t, plan)
	// Caller order cannot affect the assembled registry order.
	sources[0], sources[2] = sources[2], sources[0]
	changes, err := plan.Assemble(context.Background(), sources)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 4 || changes[0].Path != "index.yaml" || changes[1].Path != "core.yaml" || changes[2].Path != "types.yaml" || changes[3].Path != "stdlib.yaml" {
		t.Fatal(changes)
	}
	for _, source := range sources {
		doc, err := LoadDocument(source.File, source.Source, FragmentDocument, 0)
		if err != nil || doc.Version != SchemaV2 {
			t.Fatal(err)
		}
	}
}
func TestMigrationEnvelopesNoGuessedHeadersAndInvalidContext(t *testing.T) {
	for _, source := range []string{
		"schema_version: 1\npurpose: Missing area\nintegrations: []\n",
		"schema_version: 1\narea: core\nintegrations: []\n",
		"schema_version: 1\narea: null\npurpose: p\nintegrations: []\n",
		"schema_version: 1\narea: core\npurpose: 42\nintegrations: []\n",
		"schema_version: 1\narea: core\npurpose: p\nunknown: metadata\nintegrations: []\n",
		"schema_version: 1\narea: core\npurpose: p\ntarget_version: '0.2.0'\nintegrations: []\n",
	} {
		index, inputs := migrationEnvelopeFixture()
		inputs[1].Source = []byte(source)
		if plan, err := PlanMigrationEnvelopes(context.Background(), index, inputs); err == nil || plan != nil {
			t.Fatal("unknown/header anomaly accepted", plan, err)
		}
	}
	for _, change := range []string{"status_values: {}\n", "legacy_migration: {}\n"} {
		index := []byte("schema_version: 1\n" + change + "fragments: []\n")
		if plan, err := PlanMigrationEnvelopes(context.Background(), index, nil); err == nil || plan != nil {
			t.Fatal("v2 meaningless record accepted", plan, err)
		}
	}
	empty, err := PlanMigrationEnvelopes(context.Background(), []byte("schema_version: 1\nfragments: []\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := empty.Snapshot()
	if snapshot.Index.Purpose != nil || snapshot.Index.StatusValues != nil || snapshot.Index.LegacyMigration != nil {
		t.Fatal("fabricated provenance")
	}
	if changes, err := empty.Assemble(context.Background(), nil); err != nil || len(changes) != 1 {
		t.Fatal(changes, err)
	}
	index, inputs := migrationEnvelopeFixture()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if plan, err := PlanMigrationEnvelopes(ctx, index, inputs); !errors.Is(err, context.Canceled) || plan != nil {
		t.Fatal(plan, err)
	}
}
func TestMigrationEnvelopesDeterministicAndDetached(t *testing.T) {
	index, inputs := migrationEnvelopeFixture()
	first, err := PlanMigrationEnvelopes(context.Background(), index, inputs)
	if err != nil {
		t.Fatal(err)
	}
	second, err := PlanMigrationEnvelopes(context.Background(), index, inputs)
	if err != nil {
		t.Fatal(err)
	}
	before := first.Snapshot()
	if !reflect.DeepEqual(before, second.Snapshot()) {
		t.Fatal("nondeterministic plan")
	}
	snapshot := first.Snapshot()
	snapshot.IndexSource[0] = '!'
	*snapshot.Index.Purpose = "changed"
	snapshot.Index.Fragments[0].Owns = "changed"
	snapshot.Fragments[0].Header.Purpose = "changed"
	*snapshot.Fragments[0].Header.EffectiveTargetVersion = Version{text: "9.0.0"}
	index[0] = '!'
	inputs[0].Source[0] = '!'
	if !reflect.DeepEqual(before, first.Snapshot()) {
		t.Fatal("plan aliases caller memory")
	}
	fragments := migrationEnvelopeFragments(t, first)
	changes, err := first.Assemble(context.Background(), fragments)
	if err != nil {
		t.Fatal(err)
	}
	changes[0].Data[0] = '!'
	fragments[0].Source[0] = '!'
	if !reflect.DeepEqual(before, first.Snapshot()) {
		t.Fatal("assembled output aliases plan")
	}
	if !strings.Contains(string(before.IndexSource), "default_target_version: \"0.1.1\"") {
		t.Fatal("version not preserved as text")
	}
}
