package governance

import (
	"errors"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func removeFixtureKey(t *testing.T, node *yaml.Node, key string) {
	t.Helper()
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node.Content = append(node.Content[:i], node.Content[i+2:]...)
			return
		}
	}
	t.Fatal("missing fixture key", key)
}

// TestV2FullReaderDocumentBoundary ensures syntax/version failures never
// publish a partial fragment, even when its integration records are valid.
func TestV2FullReaderDocumentBoundary(t *testing.T) {
	valid := string(recordsFixture(t))
	for name, source := range map[string]string{
		"unsupported schema":          strings.Replace(valid, "schema_version: 2", "schema_version: 99", 1),
		"v1 needs adapter":            strings.Replace(valid, "schema_version: 2", "schema_version: 1", 1),
		"no guessed schema":           strings.Replace(valid, "schema_version: 2\n", "", 1),
		"duplicate root key":          valid + "\narea: duplicate\n",
		"duplicate nested key":        strings.Replace(valid, "  - id: core.example", "  - id: core.example\n    id: repeated", 1),
		"trailing document":           valid + "\n---\nextra: document\n",
		"malformed trailing document": valid + "\n---\n[\n",
		"malformed YAML":              "schema_version: 2\nintegrations: [\n",
		"anchored root":               "&unsupported\n" + valid,
	} {
		t.Run(name, func(t *testing.T) {
			fragment, err := ParseV2Fragment("example.yaml", []byte(source), nil)
			var diagnostic *Diagnostic
			if fragment != nil || !errors.As(err, &diagnostic) || diagnostic.File != "example.yaml" || diagnostic.Message == "" {
				t.Fatalf("expected actionable error without partial model: %v", err)
			}
		})
	}
	index, err := ParseV2Index("index.yaml", []byte(indexFixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(valid, "schema_version: 2\n", "", 1)
	fragment, err := ParseV2Fragment("example.yaml", []byte(source), index)
	if err != nil || !fragment.Snapshot().Header.SchemaInherited {
		t.Fatalf("explicit index inheritance failed: %v", err)
	}
}

// TestV2RequiredRecordFields is an independent inventory of the required fields
// in §§4–5. It catches accidental relaxation of the production schema tags.
func TestV2RequiredRecordFields(t *testing.T) {
	for _, tc := range []struct {
		path     []any
		required []string
	}{
		{[]any{"integrations", 0}, []string{"id", "implemented", "partial", "remaining"}},
		{[]any{"integrations", 0, "implemented", 0}, []string{"id", "description"}},
		{[]any{"integrations", 0, "verifications", 0}, []string{"result"}},
		{[]any{"integrations", 0, "notes", 0}, []string{"kind", "text"}},
		{[]any{"integrations", 0, "comments", 0}, []string{"date", "author", "text"}},
		{[]any{"integrations", 0, "audit", "targets", 0}, []string{"source", "functions"}},
		{[]any{"integrations", 0, "audit", "findings", 0}, []string{"id", "severity", "description"}},
		{[]any{"integrations", 0, "toolchain", "tools", 0}, []string{"name"}},
		{[]any{"integrations", 0, "toolchain", "directories", 0}, []string{"name", "path"}},
		{[]any{"integrations", 0, "specification", "rule_requirements", 0}, []string{"id", "paragraphs", "requirement"}},
		{[]any{"integrations", 0, "specification", "obligations", 0}, []string{"id", "requirement", "rules", "acceptance_criteria"}},
		{[]any{"integrations", 0, "specification", "version_exclusions", 0}, []string{"id", "release_series", "description"}},
		{[]any{"integrations", 0, "relationships", "integrations", 0}, []string{"id", "kind"}},
		{[]any{"integrations", 0, "design_decisions", "references", 0}, []string{"id"}},
		{[]any{"integrations", 0, "corrections", "dependency"}, []string{"required", "reason"}},
		{[]any{"integrations", 0, "evidence", "sections", 0}, []string{"name", "descriptions"}},
		{[]any{"integrations", 0, "evidence", "foundations", 0}, []string{"description"}},
		{[]any{"integrations", 0, "implementation_surface", 0}, []string{"area", "description"}},
		{[]any{"integrations", 0, "reconciliations", 0}, []string{"kind", "description"}},
		{[]any{"integrations", 0, "traceability", "groups", 0}, []string{"topic", "rules"}},
	} {
		for _, key := range tc.required {
			source := mutateRecords(t, tc.path, func(node *yaml.Node) { removeFixtureKey(t, node, key) })
			model, err := ParseV2Fragment("example.yaml", source, nil)
			var diagnostic *Diagnostic
			if model != nil || !errors.As(err, &diagnostic) || !strings.HasSuffix(diagnostic.Field, "."+key) || !strings.Contains(diagnostic.Message, "required") {
				t.Fatalf("%v/%s: %v", tc.path, key, err)
			}
		}
	}
	for _, path := range closedRecordPaths {
		source := mutateRecords(t, path, func(node *yaml.Node) { node.Content = nil })
		if _, err := ParseV2Fragment("example.yaml", source, nil); err == nil {
			t.Fatalf("accepted empty placeholder object %v", path)
		}
	}
}

// TestV2PointIdentities preserves immutable canonical/legacy names and detects
// locally provable collisions without allocating, resolving global origins or
// repairing identity. ID syntax is independent of CPU integer width.
// Contract: governance/governance-schema-v2.md §§4.2–4.3,6.3,9.
func TestV2PointIdentities(t *testing.T) {
	for _, text := range []string{"CORE-000001", "A1-999999", "CORE-1000000", "CORE-" + strings.Repeat("9", 400)} {
		id, err := ParsePointID(text)
		if err != nil || id.String() != text {
			t.Fatalf("%s: %v", text, err)
		}
	}
	for _, text := range []string{"", "core-000001", "1CORE-000001", "CORE-1", "CORE-000000", "CORE-0000001", "CORE-01000000", "CORE-000001 ", "CORE-X-000001"} {
		if _, err := ParsePointID(text); err == nil {
			t.Fatal("accepted", text)
		}
	}
	for _, tc := range []struct {
		path  []any
		value string
		field string
	}{
		{[]any{"integrations", 0, "partial", 0, "legacy_id"}, "legacy.first", "integrations[1].partial[1].legacy_id"},
		{[]any{"integrations", 0, "partial", 0, "legacy_id"}, "CORE-000001", "integrations[1].partial[1].legacy_id"},
		{[]any{"integrations", 0, "partial", 0, "legacy_id"}, " ", "integrations[1].partial[1].legacy_id"},
		{[]any{"integrations", 0, "partial", 0, "depends_on", 0}, "CORE-000002", "integrations[1].partial[1].depends_on[1]"},
		{[]any{"integrations", 0, "partial", 0, "depends_on", 0}, "bad-point", "integrations[1].partial[1].depends_on[1]"},
	} {
		source := mutateRecords(t, tc.path, func(node *yaml.Node) { node.Value = tc.value })
		model, err := ParseV2Fragment("example.yaml", source, nil)
		if model != nil {
			t.Fatal("partial model")
		}
		assertModelError(t, err, tc.field)
	}
	source := mutateRecords(t, []any{"integrations", 0, "partial", 0}, func(node *yaml.Node) {
		mappingNodeValue(node, "id").Value = "CORE-000001"
		removeFixtureKey(t, node, "depends_on") // Isolate duplicate identity from self-dependency.
	})
	_, err := ParseV2Fragment("example.yaml", source, nil)
	assertModelError(t, err, "integrations[1].partial[1].id")
	source = mutateRecords(t, []any{"integrations", 0, "partial", 0, "depends_on"}, func(node *yaml.Node) { node.Content = append(node.Content, node.Content[0]) })
	_, err = ParseV2Fragment("example.yaml", source, nil)
	assertModelError(t, err, "integrations[1].partial[1].depends_on[2]")
	source = mutateRecords(t, []any{"integrations"}, func(node *yaml.Node) { node.Content = append(node.Content, node.Content[0]) })
	_, err = ParseV2Fragment("example.yaml", source, nil)
	assertModelError(t, err, "integrations[2].id")
	source = mutateRecords(t, []any{"integrations", 0, "implemented", 0, "legacy_id"}, func(node *yaml.Node) { node.Value = "CORE-000001" })
	if _, err := ParseV2Fragment("example.yaml", source, nil); err != nil {
		t.Fatal("same-point legacy lookup is not ambiguous", err)
	}
}

// TestV2RecordScalarAndSequenceTypes rejects wrong scalar/list kinds and the
// forbidden second status/history/claim stores. Historical evidence is allowed
// to be undated and incomplete, but a present typed field is never null.
// Contract: governance/governance-schema-v2.md §§2,4,5.
func TestV2RecordScalarAndSequenceTypes(t *testing.T) {
	for _, tc := range []struct {
		path       []any
		kind       yaml.Kind
		tag, value string
	}{
		{[]any{"integrations", 0, "remaining"}, yaml.MappingNode, "!!map", ""},
		{[]any{"integrations", 0, "remaining"}, yaml.SequenceNode, "!unsupported-sequence", ""},
		{[]any{"integrations", 0, "partial", 0, "rules"}, yaml.ScalarNode, "!!str", "not a sequence"},
		{[]any{"integrations", 0, "partial", 0, "rules", 0}, yaml.SequenceNode, "!!seq", ""},
		{[]any{"integrations", 0, "partial", 0, "rules", 0}, yaml.ScalarNode, "!!int", "1"},
		{[]any{"integrations", 0, "partial", 0, "rules", 0}, yaml.ScalarNode, "!!str", " "},
		{[]any{"integrations", 0, "partial", 0, "description"}, yaml.ScalarNode, "!!bool", "false"},
		{[]any{"integrations", 0, "partial", 0, "priority"}, yaml.ScalarNode, "!!str", "urgent"},
		{[]any{"integrations", 0, "partial", 0, "created"}, yaml.ScalarNode, "!!str", "2026-02-29"},
		{[]any{"integrations", 0, "partial", 0, "completed"}, yaml.ScalarNode, "!!null", "null"},
		{[]any{"integrations", 0, "partial", 0, "implemented_in"}, yaml.ScalarNode, "!!str", "0.1"},
		{[]any{"integrations", 0, "partial", 0, "blocked_by_decisions", 0}, yaml.ScalarNode, "!!str", "CORE-000001"},
		{[]any{"integrations", 0, "partial", 0, "bugs", 0}, yaml.ScalarNode, "!!str", "correction.md"},
		{[]any{"integrations", 0, "notes", 0, "kind"}, yaml.ScalarNode, "!!str", "other"},
		{[]any{"integrations", 0, "comments", 0, "date"}, yaml.ScalarNode, "!!str", "2026-12-25T01:00:00Z"},
		{[]any{"integrations", 0, "comments", 0, "author"}, yaml.ScalarNode, "!!str", " "},
		{[]any{"integrations", 0, "documents", "primary", "revision"}, yaml.ScalarNode, "!!float", "2.0"},
		{[]any{"integrations", 0, "documents", "primary", "revision_declared"}, yaml.ScalarNode, "!!str", "false"},
		{[]any{"integrations", 0, "relationships", "integrations", 0, "kind"}, yaml.ScalarNode, "!!str", "hard-point-dependency"},
		{[]any{"integrations", 0, "reconciliations", 0, "kind"}, yaml.ScalarNode, "!!str", "other"},
	} {
		source := mutateRecords(t, tc.path, func(node *yaml.Node) { *node = yaml.Node{Kind: tc.kind, Tag: tc.tag, Value: tc.value} })
		if model, err := ParseV2Fragment("example.yaml", source, nil); err == nil || model != nil {
			t.Fatalf("accepted wrong value at %v: %v", tc.path, err)
		}
	}
	for _, key := range []string{"status", "updated", "history", "claim", "verification", "extra"} {
		source := mutateRecords(t, []any{"integrations", 0, "partial", 0}, func(node *yaml.Node) {
			node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "forbidden"})
		})
		_, err := ParseV2Fragment("example.yaml", source, nil)
		assertModelError(t, err, "integrations[1].partial[1]."+key)
	}
	source := mutateRecords(t, []any{"integrations", 0}, func(node *yaml.Node) {
		node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "status"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "implemented"})
	})
	_, err := ParseV2Fragment("example.yaml", source, nil)
	assertModelError(t, err, "integrations[1].status")
}

func TestV2SparseMetadataAndHistoricalRecords(t *testing.T) {
	for _, mutate := range []func(*yaml.Node){
		func(node *yaml.Node) { removeFixtureKey(t, node, "description") },
		func(node *yaml.Node) { removeFixtureKey(t, node, "expectation") },
	} {
		source := mutateRecords(t, []any{"integrations", 0, "specification", "required_tests", 0}, mutate)
		if _, err := ParseV2Fragment("example.yaml", source, nil); err != nil {
			t.Fatal(err)
		}
	}
	source := mutateRecords(t, []any{"integrations", 0, "specification", "required_tests", 0}, func(node *yaml.Node) {
		removeFixtureKey(t, node, "description")
		removeFixtureKey(t, node, "expectation")
	})
	if _, err := ParseV2Fragment("example.yaml", source, nil); err == nil {
		t.Fatal("test ID alone is not an expectation")
	}
	source = mutateRecords(t, []any{"integrations", 0, "documents", "primary"}, func(node *yaml.Node) { removeFixtureKey(t, node, "path") })
	if _, err := ParseV2Fragment("example.yaml", source, nil); err != nil {
		t.Fatal("primary metadata does not require invented path", err)
	}
	source = mutateRecords(t, []any{"integrations", 0, "evidence", "foundations", 0}, func(node *yaml.Node) { removeFixtureKey(t, node, "confirmed") })
	unconfirmed, err := ParseV2Fragment("example.yaml", source, nil)
	if err != nil || unconfirmed.Snapshot().Integrations[0].Evidence.Foundations[0].Confirmed != nil {
		t.Fatalf("invented foundation confirmation: %v", err)
	}
	for _, path := range [][]any{{"integrations", 0, "audit"}, {"integrations", 0, "lifecycle"}, {"integrations", 0, "documents", "primary"}} {
		key := "performed"
		if path[2] == "lifecycle" {
			key = "integration_confirmed"
		}
		if path[2] == "documents" {
			key = "revision_declared"
		}
		source := mutateRecords(t, path, func(node *yaml.Node) {
			node.Content = []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}}
		})
		if _, err := ParseV2Fragment("example.yaml", source, nil); err != nil {
			t.Fatal("explicit false is a known fact", err)
		}
	}
	for _, source := range []string{
		"schema_version: 2\narea: example\npurpose: Example\nintegrations: []\n",
		"schema_version: 2\narea: example\npurpose: Example\nintegrations: [{id: empty.example, implemented: [], partial: [], remaining: []}]\n",
	} {
		fragment, err := ParseV2Fragment("example.yaml", []byte(source), nil)
		if err != nil {
			t.Fatal(err)
		}
		if fragment.Snapshot().Header.EffectiveTargetVersion != nil {
			t.Fatal("invented target for standalone fragment")
		}
	}
}

// TestV2ContractWorkspaceExample is the complete small example in §14, checked
// through the shared local index and full fragment APIs. Local results do not
// claim a workspace scan, decision lookup, executable tests or readiness audit.
func TestV2ContractWorkspaceExample(t *testing.T) {
	index, err := ParseV2Index("example.yaml", []byte(`schema_version: 2
purpose: Example governance registry
default_target_version: "0.1.1"
fragments:
  - path: core.yaml
    owns: Example core obligations
    point_prefix: CORE
    next_point_id: 3
  - path: stdlib.yaml
    owns: Example library obligations
    implementation_scope: library
    point_prefix: STDLIB
    next_point_id: 1
`))
	if err != nil {
		t.Fatal(err)
	}
	fragment, err := ParseV2Fragment("core.yaml", []byte(`schema_version: 2
area: core
purpose: Example core
integrations:
  - id: core.example
    summary: Example integration
    rules: [rules/example.md § 1]
    implemented:
      - id: CORE-000001
        legacy_id: example-old-id
        description: Preserve the historical example behavior.
    partial: []
    remaining:
      - id: CORE-000002
        description: Add the next example behavior.
        target_version: "0.2.0"
        priority: high
        depends_on: [CORE-000001]
        expectation: The new example passes the named test.
        comments:
          - date: "2026-12-25"
            author: Example author
            text: Verify the boundary case before completion.
`), index)
	if err != nil {
		t.Fatal(err)
	}
	data := fragment.Snapshot()
	if data.Header.EffectiveTargetVersion.String() != "0.1.1" || data.Integrations[0].Area != nil || data.Integrations[0].EffectiveArea(data.Header.Area) != "core" || data.Integrations[0].Implemented[0].Verifications != nil {
		t.Fatal("altered effective defaults or invented historical evidence")
	}
	library, err := ParseV2Fragment("stdlib.yaml", []byte("schema_version: 2\narea: stdlib\npurpose: Example library\nintegrations: []\n"), index)
	if err != nil || library.Coverage() != FragmentLocal || len(library.Snapshot().Integrations) != 0 {
		t.Fatalf("%+v %v", library, err)
	}
	if index.Snapshot().Fragments[1].ImplementationScope != LibraryScope {
		t.Fatal("lost library registration")
	}
}
