package governance

import (
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"
)

func recordsFixture(t *testing.T) []byte {
	t.Helper()
	source, err := os.ReadFile("testdata/v2/records.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func fixtureNode(t *testing.T, root *yaml.Node, path []any) *yaml.Node {
	t.Helper()
	node := root
	for _, part := range path {
		switch part := part.(type) {
		case string:
			node = mappingNodeValue(node, part)
		case int:
			if node.Kind != yaml.SequenceNode || part >= len(node.Content) {
				t.Fatalf("bad test path %v", path)
			}
			node = node.Content[part]
		}
		if node == nil {
			t.Fatalf("missing test path %v", path)
		}
	}
	return node
}

func mutateRecords(t *testing.T, path []any, mutate func(*yaml.Node)) []byte {
	t.Helper()
	syntax, err := ParseYAML("example.yaml", recordsFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	mutate(fixtureNode(t, syntax.Root, path))
	source, err := yaml.Marshal(syntax.Root)
	if err != nil {
		t.Fatal(err)
	}
	return source
}

// TestV2FragmentRecords validates the complete metadata and work-point surface
// while retaining historical omissions, distinct namespaces and exact text.
// Contract: governance/governance-schema-v2.md §§2,4,5,9,11.
func TestV2FragmentRecords(t *testing.T) {
	fragment, err := ParseV2Fragment("example.yaml", recordsFixture(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	data := fragment.Snapshot()
	integration := data.Integrations[0]
	if fragment.Coverage() != FragmentLocal || len(data.Integrations) != 1 || data.Header.IntegrationCount != 1 {
		t.Fatalf("%+v", data)
	}
	if len(integration.Implemented)+len(integration.Partial)+len(integration.Remaining) != 3 {
		t.Fatal("metadata IDs counted as points")
	}
	old := integration.Implemented[0]
	if old.ID.String() != "CORE-000001" || *old.LegacyID != "legacy.first" || old.Description != "Historical multiline description.\nPreserve Unicode: räksmörgås.\n" {
		t.Fatalf("identity/text altered: %+v", old)
	}
	if old.Created != nil || old.Completed != nil || old.ImplementedIn != nil || old.Expectation != nil || old.Verifications != nil || old.Priority != nil || old.EffectivePriority() != PriorityNormal {
		t.Fatal("historical facts/defaults/evidence fabricated")
	}
	if len(integration.Verifications) != 1 || integration.Verifications[0].Date != nil || integration.Verifications[0].Command != nil {
		t.Fatal("historical verification changed or promoted")
	}
	part := integration.Partial[0]
	if part.Priority == nil || part.EffectivePriority() != PriorityHigh || part.TargetVersion.String() != "0.2.0" || part.ImplementedIn.String() != "0.1.1" || part.Completed.String() != "2025-06-01" {
		t.Fatalf("distinct planning/history lost: %+v", part)
	}
	if integration.Documents.Primary.Revision == nil || *integration.Documents.Primary.Revision != "2.0" || *integration.Repository.Head == *integration.Repository.Baseline.RepositoryHead {
		t.Fatal("distinct metadata concepts conflated")
	}
	if integration.Audit.Findings[0].ID != "historical-finding-1" || integration.Specification.VersionExclusions[0].ReleaseSeries != "0.1" || len(integration.Corrections.References) != 1 {
		t.Fatal("historical namespaces lost")
	}
	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			copy := fragment.Snapshot()
			copy.Integrations[0].Implemented[0].ID = PointID{}
			*copy.Integrations[0].Implemented[0].LegacyID = "changed"
			copy.Integrations[0].Implemented[0].Description = "changed"
			*copy.Integrations[0].Lifecycle.IntegrationConfirmed = true
			copy.Integrations[0].Evidence.Sections[0].Descriptions[0] = "changed"
			copy.Integrations[0].Partial[0].DependsOn[0] = PointID{}
			*copy.Header.TargetVersion = Version{}
		}()
	}
	workers.Wait()
	again := fragment.Snapshot()
	if again.Integrations[0].Implemented[0].ID.String() != "CORE-000001" || *again.Integrations[0].Implemented[0].LegacyID != "legacy.first" || *again.Integrations[0].Lifecycle.IntegrationConfirmed || again.Integrations[0].Partial[0].DependsOn[0].String() != "CORE-000001" || again.Integrations[0].Evidence.Sections[0].Descriptions[0] != "A historical evidence description" || again.Header.TargetVersion.String() != "0.2.0" {
		t.Fatal("snapshot mutation reached source model")
	}
}

// The paths are independently inventoried from §§4–5, not discovered from the
// production Go types. Each named closed-object boundary must reject an extra
// key, a wrong kind and null, including objects nested inside sequences.
var closedRecordPaths = [][]any{
	{"integrations", 0}, {"integrations", 0, "implemented", 0},
	{"integrations", 0, "verifications", 0}, {"integrations", 0, "notes", 0}, {"integrations", 0, "comments", 0},
	{"integrations", 0, "documents"}, {"integrations", 0, "documents", "primary"}, {"integrations", 0, "documents", "primary", "later_sync"}, {"integrations", 0, "documents", "primary", "baseline"},
	{"integrations", 0, "audit"}, {"integrations", 0, "audit", "targets", 0}, {"integrations", 0, "audit", "findings", 0},
	{"integrations", 0, "lifecycle"}, {"integrations", 0, "repository"}, {"integrations", 0, "repository", "baseline"},
	{"integrations", 0, "toolchain"}, {"integrations", 0, "toolchain", "tools", 0}, {"integrations", 0, "toolchain", "directories", 0},
	{"integrations", 0, "specification"}, {"integrations", 0, "specification", "rule_requirements", 0}, {"integrations", 0, "specification", "required_tests", 0}, {"integrations", 0, "specification", "obligations", 0}, {"integrations", 0, "specification", "version_exclusions", 0},
	{"integrations", 0, "relationships"}, {"integrations", 0, "relationships", "integrations", 0},
	{"integrations", 0, "design_decisions"}, {"integrations", 0, "design_decisions", "references", 0},
	{"integrations", 0, "corrections"}, {"integrations", 0, "corrections", "dependency"},
	{"integrations", 0, "evidence"}, {"integrations", 0, "evidence", "sections", 0}, {"integrations", 0, "evidence", "foundations", 0},
	{"integrations", 0, "implementation_surface", 0}, {"integrations", 0, "reconciliations", 0},
	{"integrations", 0, "traceability"}, {"integrations", 0, "traceability", "groups", 0}, {"integrations", 0, "implementation_plan"},
}

func TestV2ClosedRecordBoundaries(t *testing.T) {
	for _, path := range closedRecordPaths {
		for _, kind := range []string{"extra", "scalar", "null", "tag"} {
			source := mutateRecords(t, path, func(node *yaml.Node) {
				switch kind {
				case "extra":
					node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "unexpected"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "must not disappear"})
				case "scalar":
					*node = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "wrong"}
				case "null":
					*node = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
				case "tag":
					node.Tag = "!unsupported-record"
				}
			})
			model, err := ParseV2Fragment("example.yaml", source, nil)
			var diagnostic *Diagnostic
			if model != nil || !errors.As(err, &diagnostic) || diagnostic.File != "example.yaml" || diagnostic.Line < 1 || diagnostic.Field == "" {
				t.Fatalf("%v/%s: %+v %v", path, kind, model, err)
			}
			if kind == "extra" && !strings.HasSuffix(diagnostic.Field, ".unexpected") {
				t.Fatalf("wrong boundary: %v", err)
			}
		}
	}
}
