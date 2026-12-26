package governance

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func versionQueryDiscovery(t *testing.T) *WorkspaceDiscovery {
	t.Helper()
	a := `schema_version: 2
area: example
purpose: Version selection
target_version: "0.2.0"
integrations:
  - id: a.integration
    notes:
      - kind: general
        text: Preserve integration context
    specification:
      required_tests:
        - id: A-000099
          description: Contextual metadata is not a work point
    implemented:
      - id: A-000001
        description: Inherits fragment target
        implemented_in: "9.0.0"
    partial:
      - id: A-000002
        description: Prerelease build
        target_version: "0.2.0-rc.1+one"
        implemented_in: "0.1.1"
    remaining:
      - id: A-000003
        description: Future target
        target_version: "0.3.0"
      - id: A-000004
        description: Build A
        target_version: "0.2.0+buildA"
      - id: A-000005
        description: Build B
        target_version: "0.2.0+buildB"
  - id: a.empty
    implemented: []
    partial: []
    remaining: []
  - id: a.future
    target_version: "0.4.0"
    implemented: []
    partial: []
    remaining:
      - id: A-000006
        description: Entire integration filtered out
`
	b := `schema_version: 2
area: library
purpose: Explicit library scope with arbitrary filename
integrations:
  - id: b.integration
    implemented:
      - id: B-000001
        description: Inherits index target
    partial: []
    remaining: []
  - id: b.override
    target_version: "0.2.0-rc.1"
    implemented: []
    partial: []
    remaining:
      - id: B-000002
        description: Inherits integration prerelease target
`
	return originDiscovery(t, originRegistration("a.yaml", "A", "100", "")+originRegistration("b.yaml", "B", "100", "library"), map[string]string{"a.yaml": a, "b.yaml": b})
}

func selectedVersionIDs(data VersionQuerySnapshot) []string {
	ids := []string{}
	for _, fragment := range data.Fragments {
		for _, integration := range fragment.Selected.Integrations {
			for _, group := range [][]WorkPoint{integration.Implemented, integration.Partial, integration.Remaining} {
				for _, point := range group {
					ids = append(ids, point.ID.String())
				}
			}
		}
	}
	return ids
}

func TestWorkspaceVersionSelectionBeforeStatusAndProgress(t *testing.T) {
	discovery := versionQueryDiscovery(t)
	before := discovery.Snapshot()
	for _, tc := range []struct {
		name   string
		filter VersionFilter
		ids    []string
	}{
		{"all", VersionFilter{}, []string{"A-000001", "A-000002", "A-000003", "A-000004", "A-000005", "A-000006", "B-000001", "B-000002"}},
		{"exact-release", VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.2.0")}, []string{"A-000001"}},
		{"exact-build", VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.2.0+buildA")}, []string{"A-000004"}},
		{"exact-prerelease", VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.2.0-rc.1")}, []string{"B-000002"}},
		{"cumulative-release", VersionFilter{Mode: CumulativeVersions, Version: targetVersion(t, "0.2.0")}, []string{"A-000001", "A-000002", "A-000004", "A-000005", "B-000001", "B-000002"}},
		{"cumulative-prerelease", VersionFilter{Mode: CumulativeVersions, Version: targetVersion(t, "0.2.0-rc.1+boundary")}, []string{"A-000002", "B-000001", "B-000002"}},
		{"empty-selection", VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "7.0.0")}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, tc.filter)
			if err != nil || query.Coverage() != WorkspaceVersionSelectionOnly {
				t.Fatal(query, err)
			}
			data := query.Snapshot()
			if ids := selectedVersionIDs(data); !reflect.DeepEqual(ids, tc.ids) {
				t.Fatal(ids, tc.ids)
			}
			if len(data.Fragments) != 2 || data.Fragments[0].Registration.Path != "a.yaml" || data.Fragments[1].Registration.ImplementationScope != LibraryScope || len(data.Fragments[0].Selected.Integrations) != 3 {
				t.Fatal("filtered out scope/context or changed order", data)
			}
			a := data.Fragments[0]
			if len(a.Unfiltered.Integrations[0].Remaining) != 3 || a.Selected.Integrations[0].Notes[0].Text != "Preserve integration context" || len(a.Selected.Integrations[1].Remaining) != 0 || a.Unfiltered.Integrations[2].Remaining[0].ID.String() != "A-000006" {
				t.Fatal("lost unfiltered/empty/future context")
			}
			if tc.name == "exact-release" {
				current := a.Selected.Integrations[0]
				if len(current.Implemented) != 1 || len(current.Partial) != 0 || len(current.Remaining) != 0 || current.Implemented[0].ImplementedIn.String() != "9.0.0" {
					t.Fatal("status input was unfiltered or history selected work", current)
				}
			}
			target, known := query.EffectiveTargetOf(mustIdentity(t, "A-000003"))
			if !known || target.Version.String() != "0.3.0" || target.Source != TargetFromPoint {
				t.Fatal(target, known)
			}
			target, known = query.EffectiveTargetOf(mustIdentity(t, "B-000001"))
			if !known || target.Version.String() != "0.1.1" || target.Source != TargetFromIndex {
				t.Fatal(target, known)
			}
			if !reflect.DeepEqual(before, discovery.Snapshot()) {
				t.Fatal("query modified source snapshots")
			}
		})
	}
}

func TestWorkspaceVersionSelectionDetachedAndConcurrent(t *testing.T) {
	filter := VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.2.0")}
	query, err := FilterWorkspaceVersions(lockTestContext(t), versionQueryDiscovery(t), filter)
	if err != nil {
		t.Fatal(err)
	}
	*filter.Version = Version{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data := query.Snapshot()
			data.Filter.Version.text = "changed"
			data.Fragments[0].Selected.Integrations[0].Implemented[0].Description = "changed"
			data.Fragments[0].Unfiltered.Integrations[0].Notes[0].Text = "changed"
			data.Fragments[1].Registration.Path = "changed.yaml"
		}()
	}
	wg.Wait()
	data := query.Snapshot()
	if data.Filter.Version.String() != "0.2.0" || data.Fragments[0].Selected.Integrations[0].Implemented[0].Description != "Inherits fragment target" || data.Fragments[0].Unfiltered.Integrations[0].Notes[0].Text != "Preserve integration context" {
		t.Fatal("query exposed mutable state")
	}
}

func TestWorkspaceVersionSelectionValidatesExcludedData(t *testing.T) {
	for _, issue := range []string{"counter", "duplicate", "cycle", "mixed"} {
		t.Run(issue, func(t *testing.T) {
			a := identityFragment("a.integration", "remaining", "A-000001", "")
			a = strings.Replace(a, "        description: Synthetic obligation\n", "        description: Synthetic obligation\n        target_version: \"9.0.0\"\n", 1)
			b := discoverySource("2")
			counter := "2"
			switch issue {
			case "counter":
				counter = "1"
			case "duplicate":
				b = identityFragment("b.integration", "remaining", "A-000001", "")
			case "cycle":
				a = strings.Replace(a, "        target_version: \"9.0.0\"\n", "        target_version: \"9.0.0\"\n        depends_on: [B-000001]\n", 1)
				b = dependencyFragment("b.integration", "remaining", "B-000001", "A-000001")
			case "mixed":
				b = discoverySource("1")
			}
			discovery := originDiscovery(t, originRegistration("a.yaml", "A", counter, "")+originRegistration("b.yaml", "B", "2", "library"), map[string]string{"a.yaml": a, "b.yaml": b})
			query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.1.1")})
			if query != nil || err == nil {
				t.Fatal("filter hid invalid workspace data", query, err)
			}
		})
	}
	for _, discovery := range []*WorkspaceDiscovery{nil, {}} {
		if query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{}); query != nil || !errors.Is(err, ErrIdentityCoverage) {
			t.Fatal(query, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if query, err := FilterWorkspaceVersions(ctx, nil, VersionFilter{}); query != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(query, err)
	}
}

func TestWorkspaceVersionSelectionEmptyWorkspaceAndInvalidFilter(t *testing.T) {
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n")
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.1.1")})
	if err != nil || query.Snapshot().Fragments == nil || len(query.Snapshot().Fragments) != 0 {
		t.Fatal(query, err)
	}
	if _, known := query.EffectiveTargetOf(mustIdentity(t, "A-000099")); known {
		t.Fatal("fabricated target")
	}
	if query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{Mode: ExactVersion}); query != nil || err == nil {
		t.Fatal(query, err)
	}
}
