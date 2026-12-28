package governance

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const migrationPointsFixture = `schema_version: 1
area: example
purpose: Canonical legacy shapes
integrations:
  - id: compiler.incremental-compilation-v1
    status: partial
    rules: [rules/compiler/compiler_pipeline.md]
    required_tests:
      - id: test-requirement-not-a-point
        expectation: Keep this as metadata
    verification:
      - command: historical command
        result: Historical integration result
    remaining:
      - "  Exact text: true 2020-01-01 λ 👋  "
      - id: legacy-acceptance
        expectation: Explicit acceptance text
    partial:
      - id: compiler.incremental-compilation-v1.snapshot-generations
        description: >-
          Implement canonical logical snapshot/generation tracking and fail-closed
          publication so obsolete work cannot overwrite current compilation state.
    implemented:
      - Historical text
  - id: compiler.empty
    summary: Preserve empty historical integration
  - id: compiler.next
    remaining:
      - Next owner
`

func TestMigrationPointListsOrderIdentityAndHistory(t *testing.T) {
	inputs := []MigrationPointInput{{File: "compiler.yaml", Source: []byte(migrationPointsFixture)}, {File: "stdlib.yaml", Source: []byte("schema_version: 1\narea: stdlib\npurpose: Library\nintegrations: [{id: library.example, remaining: [Library task]}]\n")}}
	plan, err := planMigrationPointTest(t, inputs)
	if err != nil {
		t.Fatal(err)
	}
	data := plan.Snapshot()
	if plan.Coverage() != MigrationPointListsOnly || len(data.Fragments) != 2 || len(data.Identities) != 6 || len(data.InsertedLists) != 7 {
		t.Fatal(data)
	}
	if data.Counts != (MigrationPointCounts{Implemented: 1, Partial: 1, Remaining: 4}) {
		t.Fatal(data.Counts)
	}
	first := data.Fragments[0]
	if first.Prefix != "COMP" || first.NextPointID.String() != "6" || first.SHA256 != migrationSourceHash(inputs[0].Source) {
		t.Fatal(first)
	}
	if first.Integrations[0].Implemented[0].ID.String() != "COMP-000001" || first.Integrations[0].Partial[0].ID.String() != "COMP-000002" || first.Integrations[0].Remaining[0].ID.String() != "COMP-000003" || first.Integrations[2].Remaining[0].ID.String() != "COMP-000005" {
		t.Fatal(first)
	}
	point := first.Integrations[0].Partial[0]
	if point.LegacyID == nil || *point.LegacyID != "compiler.incremental-compilation-v1.snapshot-generations" || point.Expectation != nil {
		t.Fatal(point)
	}
	if first.Integrations[0].Remaining[0].Description != "  Exact text: true 2020-01-01 λ 👋  " {
		t.Fatal("task text changed")
	}
	expected := first.Integrations[0].Remaining[1]
	if expected.Expectation == nil || *expected.Expectation != "Explicit acceptance text" || expected.Description != *expected.Expectation || *expected.LegacyID != "legacy-acceptance" {
		t.Fatal(expected)
	}
	for _, fragment := range data.Fragments {
		for _, owner := range fragment.Integrations {
			for _, group := range [][]WorkPoint{owner.Implemented, owner.Partial, owner.Remaining} {
				for _, point := range group {
					if point.Created != nil || point.Completed != nil || point.Priority != nil || point.TargetVersion != nil || point.ImplementedIn != nil || point.Verifications != nil || point.Comments != nil || point.Notes != nil || point.DependsOn != nil || point.BlockedByDecisions != nil || point.Rules != nil || point.Tests != nil || point.Code != nil || point.Bugs != nil {
						t.Fatal("fabricated history or metadata", point)
					}
				}
			}
		}
	}
	empty := first.Integrations[1]
	if empty.Implemented == nil || empty.Partial == nil || empty.Remaining == nil {
		t.Fatal("missing state lists were not inserted")
	}
	for i, mapping := range data.Identities {
		if mapping.Source.Line == 0 || mapping.Source.PointIndex < 1 || mapping.Source.IntegrationID == "" || mapping.CanonicalID == "" {
			t.Fatal(i, mapping)
		}
	}
	if data.Identities[0].Source.List != "implemented" || data.Identities[1].Source.List != "partial" || data.Identities[2].SourceTextField != "text" || data.Identities[3].SourceTextField != "expectation" {
		t.Fatal(data.Identities)
	}
	if data.Fragments[1].Prefix != "STDLIB" || data.Fragments[1].NextPointID.String() != "2" {
		t.Fatal(data.Fragments[1])
	}
}
func TestMigrationPointListsDeterministicDetachedAndInherited(t *testing.T) {
	source := []byte(strings.TrimPrefix(migrationPointsFixture, "schema_version: 1\n"))
	input := []MigrationPointInput{{File: "compiler.yaml", Source: source}}
	first, err := planMigrationPointTest(t, input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := planMigrationPointTest(t, input)
	if err != nil {
		t.Fatal(err)
	}
	before := first.Snapshot()
	if !before.Fragments[0].SchemaInherited || !reflect.DeepEqual(before, second.Snapshot()) {
		t.Fatal("nondeterministic conversion")
	}
	copy := first.Snapshot()
	copy.Fragments[0].Integrations[0].Partial[0].Description = "changed"
	*copy.Fragments[0].Integrations[0].Partial[0].LegacyID = "changed"
	*copy.Identities[1].LegacyID = "changed"
	copy.InsertedLists[0].Field = "changed"
	source[0] = '!'
	if !reflect.DeepEqual(before, first.Snapshot()) {
		t.Fatal("projection aliases transport/source memory")
	}
	empty, err := planMigrationPointTest(t, nil)
	if err != nil || len(empty.Snapshot().Fragments) != 0 {
		t.Fatal(empty, err)
	}
}
func TestMigrationPointListsRejectsMalformedAndAmbiguousInput(t *testing.T) {
	cases := map[string]string{
		"schema2":            "schema_version: 2\nintegrations: []\n",
		"unsupported":        "schema_version: 99\nintegrations: []\n",
		"nonobject":          "[]\n",
		"missing owners":     "schema_version: 1\n",
		"null owners":        "integrations: null\n",
		"scalar owner":       "integrations: [true]\n",
		"no id":              "integrations: [{}]\n",
		"empty id":           "integrations: [{id: ' '}]\n",
		"numeric id":         "integrations: [{id: 42}]\n",
		"null list":          "integrations: [{id: test, remaining: null}]\n",
		"mapping list":       "integrations: [{id: test, remaining: {id: task}}]\n",
		"scalar list":        "integrations: [{id: test, remaining: task}]\n",
		"duplicate key":      "integrations: [{id: test, id: other}]\n",
		"alias":              "integrations: [&owner {id: test}, *owner]\n",
		"second document":    "integrations: []\n---\nintegrations: []\n",
		"malformed trailing": "integrations: []\n---\n[\n",
	}
	for name, point := range map[string]string{
		"null": "null", "bool": "true", "number": "42", "timestamp": "2020-01-01", "blank": "'  '", "array": "[task]",
		"prose mapping": "{Task: text}", "no legacy": "{description: task}", "numeric legacy": "{id: 42, description: task}",
		"null text": "{id: old, description: null}", "both texts": "{id: old, description: task, expectation: target}",
		"extra field": "{id: old, description: task, completed: '2000-01-01'}",
		"swallowed":   "'first  - second'",
	} {
		cases[name] = "integrations: [{id: test, remaining: [" + point + "]}]\n"
	}
	cases["duplicate text"] = "integrations: [{id: test, implemented: [task], remaining: [task]}]\n"
	cases["duplicate integration"] = "integrations: [{id: test}, {id: test}]\n"
	cases["duplicate legacy"] = "integrations: [{id: test, partial: [{id: old, description: first}], remaining: [{id: old, description: second}]}]\n"
	cases["canonical alias collision"] = "integrations: [{id: test, partial: [{id: COMP-000002, description: first}], remaining: [second]}]\n"
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			result, err := planMigrationPointTest(t, []MigrationPointInput{{File: "compiler.yaml", Source: []byte(source)}})
			if err == nil || result != nil {
				t.Fatal("must not return a partial candidate", result, err)
			}
			var diagnostic *Diagnostic
			if !errors.As(err, &diagnostic) || (diagnostic.File != "compiler.yaml" && diagnostic.File != "index.yaml") {
				t.Fatal("missing source diagnostic", err)
			}
		})
	}
}
func TestMigrationPointListsGlobalNamespacesAndSourceLocations(t *testing.T) {
	input := func(file, id, legacy string) MigrationPointInput {
		return MigrationPointInput{File: file, Source: []byte(fmt.Sprintf("integrations:\n  - id: %s\n    remaining:\n      - id: %s\n        description: task\n", id, legacy))}
	}
	for _, inputs := range [][]MigrationPointInput{
		{input("core.yaml", "first", "old"), input("stdlib.yaml", "second", "old")},
		{input("core.yaml", "same", "one"), input("stdlib.yaml", "same", "two")},
		{input("core.yaml", "first", "TYPE-000001"), input("types.yaml", "second", "old")},
		{input("core.yaml", "first", "one"), input("core.yaml", "second", "two")},
		{input("unapproved.yaml", "first", "one")},
		{input("../core.yaml", "first", "one")},
	} {
		plan, err := planMigrationPointTest(t, inputs)
		if err == nil || plan != nil {
			t.Fatal(inputs, plan, err)
		}
	}
	// An already canonical historical spelling may remain its own explicit alias.
	plan, err := planMigrationPointTest(t, []MigrationPointInput{input("core.yaml", "first", "CORE-000001")})
	if err != nil {
		t.Fatal(err)
	}
	point := plan.Snapshot().Fragments[0].Integrations[0].Remaining[0]
	if point.LegacyID == nil || *point.LegacyID != point.ID.String() {
		t.Fatal(point)
	}
	// Canonical identity is not inferred from a legacy spelling, and equal task
	// descriptions with distinct historical IDs are separate logical records.
	source := []byte("integrations: [{id: first, remaining: [{id: old-one, description: task}, {id: old-two, description: task}]}]\n")
	if _, err := planMigrationPointTest(t, []MigrationPointInput{{File: "core.yaml", Source: source}}); err != nil {
		t.Fatal(err)
	}
	source = []byte("integrations:\n  - id: test\n    remaining:\n      - true\n")
	_, err = planMigrationPointTest(t, []MigrationPointInput{{File: "core.yaml", Source: source}})
	var diagnostic *Diagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Line != 4 || diagnostic.Field != "integrations[1].remaining[1]" {
		t.Fatal(err)
	}
}
func TestMigrationPointIDsAndLockedPrefixes(t *testing.T) {
	for _, number := range []string{"1", "999999", "1000000", "18446744073709551616", strings.Repeat("9", 400)} {
		n, _ := new(big.Int).SetString(number, 10)
		id, err := migrationPointID("CORE", n)
		if err != nil {
			t.Fatal(err)
		}
		suffix := strings.TrimPrefix(id.String(), "CORE-")
		actual, _ := new(big.Int).SetString(suffix, 10)
		if actual.Cmp(n) != 0 || len(suffix) < 6 {
			t.Fatal(id)
		}
	}
	source, err := os.ReadFile(filepath.Join("..", "..", "governance", "governance-schema-v2.md"))
	if err != nil {
		t.Fatal(err)
	}
	section := strings.Split(strings.Split(string(source), "### 3.2 Locked initial prefix registry")[1], "### 3.3")[0]
	count := 0
	for _, line := range strings.Split(section, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) != 4 || !strings.HasSuffix(strings.TrimSpace(cells[1]), ".yaml") {
			continue
		}
		count++
		file, prefix := strings.TrimSpace(cells[1]), strings.TrimSpace(cells[2])
		if initialMigrationPrefixes[file] != prefix {
			t.Fatal("locked policy mismatch", file, prefix)
		}
	}
	if count != len(initialMigrationPrefixes) {
		t.Fatal("unapproved or missing initial prefixes")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if plan, err := PlanMigrationPointLists(ctx, []byte("schema_version: 1\nfragments: []\n"), []MigrationPointInput{{File: "core.yaml", Source: []byte("integrations: []")}}); !errors.Is(err, context.Canceled) || plan != nil {
		t.Fatal(plan, err)
	}
}

func planMigrationPointTest(t *testing.T, inputs []MigrationPointInput) (*MigrationPointPlan, error) {
	t.Helper()
	index := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	index.Content = append(index.Content, pointText("schema_version"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"})
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	seen := map[string]bool{}
	for _, input := range inputs {
		if seen[input.File] {
			continue
		}
		seen[input.File] = true
		entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setPointText(entry, "path", input.File, false)
		setPointText(entry, "owns", "Synthetic owner", false)
		list.Content = append(list.Content, entry)
	}
	replacePointField(index, "fragments", list)
	source, err := encodeYAMLDocument(index)
	if err != nil {
		t.Fatal(err)
	}
	return PlanMigrationPointLists(context.Background(), source, inputs)
}
