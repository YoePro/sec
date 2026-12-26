package governance

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func targetVersion(t *testing.T, text string) *Version {
	t.Helper()
	value, err := ParseVersion(text)
	if err != nil {
		t.Fatal(err)
	}
	return &value
}

func targetIndex(t *testing.T, text string) *Index {
	t.Helper()
	index, err := ParseV2Index("index.yaml", []byte("schema_version: 2\ndefault_target_version: \""+text+"\"\nfragments: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	return index
}

func TestEffectiveTargetPrecedenceAndAbsence(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		t.Run(fmt.Sprintf("scopes-%04b", mask), func(t *testing.T) {
			point := WorkPoint{ImplementedIn: targetVersion(t, "0.0.9")}
			integration := Integration{}
			fragment := FragmentHeader{SchemaVersion: SchemaV2, EffectiveTargetVersion: targetVersion(t, "999.0.0")}
			var index *Index
			expected := ""
			source := TargetSource("")
			if mask&1 != 0 {
				index = targetIndex(t, "0.1.1")
				expected = "0.1.1"
				source = TargetFromIndex
			}
			if mask&2 != 0 {
				fragment.TargetVersion = targetVersion(t, "0.2.0-rc.1+fragment")
				expected = fragment.TargetVersion.String()
				source = TargetFromFragment
			}
			if mask&4 != 0 {
				integration.TargetVersion = targetVersion(t, "0.3.0+integration")
				expected = integration.TargetVersion.String()
				source = TargetFromIntegration
			}
			if mask&8 != 0 {
				point.TargetVersion = targetVersion(t, "0.4.0-beta.2+point")
				expected = point.TargetVersion.String()
				source = TargetFromPoint
			}
			beforePoint, beforeIntegration, beforeFragment := cloneRecord(point), cloneRecord(integration), cloneRecord(fragment)
			result, err := ResolveEffectiveTarget(point, integration, fragment, index)
			if mask == 0 {
				if !errors.Is(err, ErrTargetUnavailable) || result.Source != "" {
					t.Fatal(result, err)
				}
			} else if err != nil || result.Version.String() != expected || result.Source != source {
				t.Fatal(result, err, expected, source)
			}
			result.Version = Version{}
			if !reflect.DeepEqual(point, beforePoint) || !reflect.DeepEqual(integration, beforeIntegration) || !reflect.DeepEqual(fragment, beforeFragment) {
				t.Fatal("resolution changed authored/default/history facts")
			}
		})
	}
}

func TestEffectiveTargetHistoricalVersionIsNeverInferred(t *testing.T) {
	index := targetIndex(t, "0.8.0+configured")
	point := WorkPoint{}
	result, err := ResolveEffectiveTarget(point, Integration{}, FragmentHeader{}, index)
	if err != nil || result.Source != TargetFromIndex || result.Version.String() != "0.8.0+configured" || point.ImplementedIn != nil || point.TargetVersion != nil {
		t.Fatal(result, point, err)
	}
	point.ImplementedIn = targetVersion(t, "9.0.0")
	if result, err := ResolveEffectiveTarget(point, Integration{}, FragmentHeader{}, nil); !errors.Is(err, ErrTargetUnavailable) || result.Source != "" {
		t.Fatal("implementation history became target", result, err)
	}
	point.TargetVersion = targetVersion(t, "0.1.0")
	if result, err := ResolveEffectiveTarget(point, Integration{}, FragmentHeader{}, index); err != nil || result.Version.String() != "0.1.0" || point.ImplementedIn.String() != "9.0.0" {
		t.Fatal(result, err)
	}
}

func TestExplicitInitialMigrationTarget(t *testing.T) {
	point := WorkPoint{ImplementedIn: targetVersion(t, "3.0.0")}
	integration := Integration{}
	fragment := FragmentHeader{SchemaVersion: SchemaV2}
	for _, source := range []TargetSource{TargetFromMigrationDefault, TargetFromFragment, TargetFromIntegration, TargetFromPoint} {
		switch source {
		case TargetFromFragment:
			fragment.TargetVersion = targetVersion(t, "0.2.0")
		case TargetFromIntegration:
			integration.TargetVersion = targetVersion(t, "0.3.0")
		case TargetFromPoint:
			point.TargetVersion = targetVersion(t, "0.4.0")
		}
		result, err := ResolveMigrationTarget(point, integration, fragment)
		expected := map[TargetSource]string{TargetFromMigrationDefault: "0.1.1", TargetFromFragment: "0.2.0", TargetFromIntegration: "0.3.0", TargetFromPoint: "0.4.0"}[source]
		if err != nil || result.Source != source || result.Version.String() != expected || point.ImplementedIn.String() != "3.0.0" {
			t.Fatal(result, err)
		}
	}
	if InitialMigrationTargetVersion != "0.1.1" || fragment.EffectiveTargetVersion != nil {
		t.Fatal("migration materialized defaults")
	}
	if _, err := ResolveEffectiveTarget(WorkPoint{}, Integration{}, FragmentHeader{}, nil); !errors.Is(err, ErrTargetUnavailable) {
		t.Fatal("migration default leaked into ordinary lookup", err)
	}
}

func TestEffectiveTargetRejectsExplicitInvalidValuesAndIndexContexts(t *testing.T) {
	valid := targetVersion(t, "1.0.0")
	for _, tc := range []struct {
		name, field string
		point       WorkPoint
		integration Integration
		fragment    FragmentHeader
		index       *Index
	}{
		{name: "point-zero", field: "point.target_version", point: WorkPoint{TargetVersion: &Version{}}, index: targetIndex(t, "0.1.1")},
		{name: "overridden-integration-zero", field: "integration.target_version", point: WorkPoint{TargetVersion: valid}, integration: Integration{TargetVersion: &Version{}}},
		{name: "overridden-fragment-zero", field: "fragment.target_version", point: WorkPoint{TargetVersion: valid}, fragment: FragmentHeader{TargetVersion: &Version{}}},
		{name: "zero-index", field: "index.default_target_version", point: WorkPoint{TargetVersion: valid}, index: &Index{}},
		{name: "invalid-index-default", field: "index.default_target_version", point: WorkPoint{TargetVersion: valid}, index: &Index{data: IndexSnapshot{SchemaVersion: SchemaV2, DefaultTargetVersion: Version{text: "1.2"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := ResolveEffectiveTarget(tc.point, tc.integration, tc.fragment, tc.index)
			var diagnostic *Diagnostic
			if result.Source != "" || !errors.As(err, &diagnostic) || diagnostic.Field != tc.field {
				t.Fatal(result, err)
			}
		})
	}
	if _, err := ResolveMigrationTarget(WorkPoint{TargetVersion: &Version{}}, Integration{}, FragmentHeader{}); err == nil {
		t.Fatal("migration repaired invalid explicit target")
	}
}

func TestEffectiveTargetExactSpellingAndConcurrentReads(t *testing.T) {
	spelling := strings.Repeat("9", 80) + ".0.0-rc.1+Build.00002"
	index := targetIndex(t, spelling)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := ResolveEffectiveTarget(WorkPoint{}, Integration{}, FragmentHeader{}, index)
			if err != nil || result.Version.String() != spelling || result.Source != TargetFromIndex {
				t.Error(result, err)
			}
			result.Version = Version{}
		}()
	}
	wg.Wait()
	if index.Snapshot().DefaultTargetVersion.String() != spelling {
		t.Fatal("derived targets alias the index")
	}
}

func TestEffectiveTargetsFromClosedFragmentModels(t *testing.T) {
	source := `schema_version: 2
area: example
purpose: Target inheritance
target_version: "0.2.0"
integrations:
  - id: example.integration
    target_version: "0.3.0"
    implemented:
      - id: A-000001
        description: Historical completed point
        implemented_in: "0.0.9"
    partial:
      - id: A-000002
        description: Partly completed point
        target_version: "0.4.0"
        implemented_in: "0.1.0"
    remaining:
      - id: A-000003
        description: Planned point with unknown history
`
	index := targetIndex(t, "0.1.1")
	fragment, err := ParseV2Fragment("example.yaml", []byte(source), index)
	if err != nil {
		t.Fatal(err)
	}
	before := fragment.Snapshot()
	if before.Header.EffectiveTargetVersion.String() != "0.2.0" {
		t.Fatal(before.Header)
	}
	integration := before.Integrations[0]
	for _, group := range []struct {
		points []WorkPoint
		target string
	}{{integration.Implemented, "0.3.0"}, {integration.Partial, "0.4.0"}, {integration.Remaining, "0.3.0"}} {
		for _, point := range group.points {
			result, err := ResolveEffectiveTarget(point, integration, before.Header, index)
			if err != nil || result.Version.String() != group.target {
				t.Fatal(result, err)
			}
		}
	}
	after := fragment.Snapshot()
	if !reflect.DeepEqual(before, after) || after.Integrations[0].Remaining[0].ImplementedIn != nil || after.Integrations[0].Implemented[0].ImplementedIn.String() != "0.0.9" {
		t.Fatal("rewrote historical facts")
	}
}
