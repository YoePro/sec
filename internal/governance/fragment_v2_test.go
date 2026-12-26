package governance

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func fragmentFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/v2/fragment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestV2FragmentHeaderInheritance keeps schema/target inheritance separate from
// historical implementation versions and from guessed standalone defaults.
// Contract: governance/governance-schema-v2.md §§2.2,3.3,6.1,9.
func TestV2FragmentHeaderInheritance(t *testing.T) {
	index, err := ParseV2Index("example.yaml", []byte(indexFixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                                      string
		withIndex, explicitSchema, explicitTarget bool
	}{
		{"standalone explicit target", false, true, true},
		{"standalone unknown target", false, true, false},
		{"indexed explicit defaults", true, true, true},
		{"indexed inherited target", true, true, false},
		{"indexed inherited schema", true, false, true},
		{"indexed inherited both", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := fragmentFixture(t)
			if !tc.explicitSchema {
				source = strings.Replace(source, "schema_version: 2\n", "", 1)
			}
			if !tc.explicitTarget {
				source = strings.Replace(source, "target_version: \"0.2.0-rc.1+local\"\n", "", 1)
			}
			var context *Index
			if tc.withIndex {
				context = index
			}
			header, err := ParseV2FragmentHeader("example.yaml", []byte(source), context)
			if err != nil {
				t.Fatal(err)
			}
			if header.Coverage() != FragmentHeaderOnly || header.SchemaVersion != SchemaV2 || header.SchemaInherited == tc.explicitSchema || header.Area != "core" || header.Purpose != "Example core obligations" || header.IntegrationCount != 0 {
				t.Fatalf("%+v", header)
			}
			if (header.TargetVersion != nil) != tc.explicitTarget {
				t.Fatal("fabricated or lost declared target")
			}
			if tc.explicitTarget {
				if header.TargetVersion.String() != "0.2.0-rc.1+local" || header.EffectiveTargetVersion.String() != "0.2.0-rc.1+local" {
					t.Fatalf("%+v", header)
				}
			} else if tc.withIndex {
				if header.EffectiveTargetVersion.String() != "0.1.1" {
					t.Fatal(header.EffectiveTargetVersion)
				}
				*header.EffectiveTargetVersion = Version{}
				if index.Snapshot().DefaultTargetVersion.String() != "0.1.1" {
					t.Fatal("header mutated index")
				}
			} else if header.EffectiveTargetVersion != nil {
				t.Fatal("guessed a target without index or declaration")
			}
		})
	}
	// This is explicitly a header result: integration internals are not yet
	// validated and must never be presented as a fully checked v2 document.
	source := strings.Replace(fragmentFixture(t), "integrations: []", "integrations: [{not_yet_validated: true}]", 1)
	header, err := ParseV2FragmentHeader("example.yaml", []byte(source), nil)
	if err != nil || header.IntegrationCount != 1 || header.Coverage() != FragmentHeaderOnly {
		t.Fatalf("%+v %v", header, err)
	}
}

// TestV2FragmentHeaderFailures covers all root fields and the unvalidated
// integration-body boundary without falling back to v1 or partial results.
// Contract: governance/governance-schema-v2.md §§2.1–2.2,3.3,9.
func TestV2FragmentHeaderFailures(t *testing.T) {
	for _, tc := range []struct{ name, old, replacement, field string }{
		{"missing standalone schema", "schema_version: 2\n", "", "schema_version"},
		{"legacy schema", "schema_version: 2", "schema_version: 1", "schema_version"},
		{"unsupported schema", "schema_version: 2", "schema_version: 3", "schema_version"},
		{"schema wrong type", "schema_version: 2", "schema_version: \"2\"", "schema_version"},
		{"missing area", "area: core\n", "", "area"},
		{"blank area", "area: core", "area: \" \"", "area"},
		{"null area", "area: core", "area: null", "area"},
		{"missing purpose", "purpose: Example core obligations\n", "", "purpose"},
		{"blank purpose", "purpose: Example core obligations", "purpose: \" \"", "purpose"},
		{"typed purpose", "purpose: Example core obligations", "purpose: false", "purpose"},
		{"target grammar", "target_version: \"0.2.0-rc.1+local\"", "target_version: \"0.2\"", "target_version"},
		{"target null", "target_version: \"0.2.0-rc.1+local\"", "target_version: null", "target_version"},
		{"missing bodies", "integrations: []\n", "", "integrations"},
		{"null bodies", "integrations: []", "integrations: null", "integrations"},
		{"mapping bodies", "integrations: []", "integrations: {}", "integrations"},
		{"scalar integration", "integrations: []", "integrations: [wrong]", "integrations[1]"},
		{"unknown header field", "area: core", "area: core\nimplementation_scope: library", "implementation_scope"},
		{"unknown prefix", "area: core", "area: core\npoint_prefix: CORE", "point_prefix"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.Replace(fragmentFixture(t), tc.old, tc.replacement, 1)
			header, err := ParseV2FragmentHeader("example.yaml", []byte(source), nil)
			if header != nil {
				t.Fatal("partial header returned")
			}
			assertModelError(t, err, tc.field)
		})
	}
	header, err := ParseV2FragmentHeader("example.yaml", []byte(fragmentFixture(t)), &Index{})
	var diagnostic *Diagnostic
	if header != nil || !errors.As(err, &diagnostic) || diagnostic.Field != "index" {
		t.Fatalf("malformed index treated as absent: %+v %v", header, err)
	}
}
