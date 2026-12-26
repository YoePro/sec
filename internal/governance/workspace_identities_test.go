package governance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func identityFragment(integration, list, point, legacy string) string {
	source := "schema_version: 2\narea: example\npurpose: Synthetic identities\nintegrations:\n  - id: " + integration + "\n    implemented: []\n    partial: []\n    remaining: []\n"
	if point == "" {
		return source
	}
	points := "    " + list + ":\n      - id: " + point + "\n        description: Synthetic obligation\n"
	if legacy != "" {
		points += fmt.Sprintf("        legacy_id: %q\n", legacy)
	}
	return strings.Replace(source, "    "+list+": []\n", points, 1)
}

func identityDiscovery(t *testing.T, a, b string) *WorkspaceDiscovery {
	t.Helper()
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", discoveryIndex(discoveryRegistration("a.yaml", "A", "")+discoveryRegistration("b.yaml", "B", "library")))
	writeDiscoveryFile(t, ledger, "a.yaml", a)
	writeDiscoveryFile(t, ledger, "b.yaml", b)
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	return discovery
}

func mustIdentity(t *testing.T, text string) PointID {
	t.Helper()
	id, err := ParsePointID(text)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestWorkspaceIdentityIndex(t *testing.T) {
	a := identityFragment("a.integration", "implemented", "A-000001", "legacy.first")
	// Contextual metadata IDs are not work-point/integration identities.
	a += "    specification:\n      required_tests:\n        - id: B-000001\n          description: A contextual test requirement\n    audit:\n      findings:\n        - id: B-000001\n          severity: medium\n          description: Historical finding\n"
	b := identityFragment("A-000001", "partial", "B-000001", "B-000001")
	discovery := identityDiscovery(t, a, b)
	index, err := ValidateWorkspaceIdentities(lockTestContext(t), discovery)
	if err != nil || index.Coverage() != WorkspaceIdentitiesOnly {
		t.Fatal(index, err)
	}
	data := index.Snapshot()
	if len(data.Integrations) != 2 || len(data.Points) != 2 || len(data.LegacyIDs) != 2 {
		t.Fatalf("counted contextual metadata as identities: %+v", data)
	}
	point, ok := index.Point(mustIdentity(t, "A-000001"))
	if !ok || point.File != "a.yaml" || point.Line < 1 || point.IntegrationID != "a.integration" || point.List != "implemented" || point.PointIndex != 1 || point.Field != "integrations[1].implemented[1].id" {
		t.Fatal("lost canonical location", point, ok)
	}
	integration, ok := index.Integration("A-000001")
	if !ok || integration.File != "b.yaml" || integration.List != "" {
		t.Fatal("conflated integration/point namespaces", integration, ok)
	}
	legacyPoint, legacy, ok := index.Legacy("legacy.first")
	if !ok || legacyPoint.String() != "A-000001" || legacy.File != "a.yaml" || legacy.Field != "integrations[1].implemented[1].legacy_id" {
		t.Fatal("lost legacy identity/location", legacyPoint, legacy, ok)
	}
	if _, _, ok := index.Legacy("A-000001"); ok {
		t.Fatal("legacy lookup silently fell back to canonical")
	}
	if _, ok := index.Point(PointID{}); ok {
		t.Fatal("fabricated zero canonical identity")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			copy := index.Snapshot()
			copy.Points[0].ID = PointID{}
			copy.Points[0].Location.File = "changed.yaml"
			copy.LegacyIDs[0].ID = "changed"
			if _, ok := index.Integration("a.integration"); !ok {
				t.Error("concurrent read lost integration")
			}
		}()
	}
	wg.Wait()
	if index.Snapshot().Points[0].ID.String() != "A-000001" || index.Snapshot().LegacyIDs[0].ID != "legacy.first" {
		t.Fatal("identity snapshots alias the validated index")
	}
}

func TestWorkspaceCanonicalCollisionsAcrossEveryState(t *testing.T) {
	for _, aState := range []string{"implemented", "partial", "remaining"} {
		for _, bState := range []string{"implemented", "partial", "remaining"} {
			t.Run(aState+"/"+bState, func(t *testing.T) {
				discovery := identityDiscovery(t, identityFragment("a.integration", aState, "A-000001", "a.legacy"), identityFragment("b.integration", bState, "A-000001", "b.legacy"))
				index, err := ValidateWorkspaceIdentities(lockTestContext(t), discovery)
				var diagnostic *Diagnostic
				if index != nil || !errors.As(err, &diagnostic) || diagnostic.File != "b.yaml" || diagnostic.Line < 1 || diagnostic.Field != "integrations[1]."+bState+"[1].id" || !strings.Contains(diagnostic.Message, "a.yaml:") {
					t.Fatalf("collision lacked both locations: %+v %v", index, err)
				}
			})
		}
	}
}

func TestWorkspaceIntegrationAndLegacyCollisions(t *testing.T) {
	for _, tc := range []struct {
		name, aIntegration, bIntegration, aLegacy, bLegacy, file, field string
	}{
		{"integration", "same.integration", "same.integration", "old.a", "old.b", "b.yaml", "integrations[1].id"},
		{"legacy", "a.integration", "b.integration", "old.same", "old.same", "b.yaml", "integrations[1].remaining[1].legacy_id"},
		{"legacy-before-canonical", "a.integration", "b.integration", "B-000001", "old.b", "a.yaml", "integrations[1].remaining[1].legacy_id"},
		{"legacy-after-canonical", "a.integration", "b.integration", "old.a", "A-000001", "b.yaml", "integrations[1].remaining[1].legacy_id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			discovery := identityDiscovery(t, identityFragment(tc.aIntegration, "remaining", "A-000001", tc.aLegacy), identityFragment(tc.bIntegration, "remaining", "B-000001", tc.bLegacy))
			index, err := ValidateWorkspaceIdentities(lockTestContext(t), discovery)
			var diagnostic *Diagnostic
			if index != nil || !errors.As(err, &diagnostic) || diagnostic.File != tc.file || diagnostic.Field != tc.field || diagnostic.Line < 1 || !strings.Contains(diagnostic.Message, "first definition at") {
				t.Fatal(index, err)
			}
		})
	}
}

func TestWorkspaceIdentityCoverageAndLocalValidation(t *testing.T) {
	for _, discovery := range []*WorkspaceDiscovery{nil, {}} {
		if index, err := ValidateWorkspaceIdentities(lockTestContext(t), discovery); index != nil || !errors.Is(err, ErrIdentityCoverage) {
			t.Fatal("standalone/zero context became global success", index, err)
		}
	}
	standalone, err := ParseV2Fragment("standalone.yaml", []byte(identityFragment("standalone.integration", "remaining", "A-000001", "")), nil)
	if err != nil || standalone.Coverage() != FragmentLocal {
		t.Fatal(standalone, err)
	}
	mixed := identityDiscovery(t, identityFragment("a.integration", "remaining", "A-000001", ""), discoverySource("1"))
	if index, err := ValidateWorkspaceIdentities(lockTestContext(t), mixed); index != nil || !errors.Is(err, ErrIdentityCoverage) || !strings.Contains(err.Error(), "mixed-schema") {
		t.Fatal("unmigrated records became global IDs", index, err)
	}
	bad := identityDiscovery(t, identityFragment("a.integration", "remaining", "A-000001", ""), discoverySource("2")+"unvalidated_body: true\n")
	if index, err := ValidateWorkspaceIdentities(lockTestContext(t), bad); index != nil || err == nil {
		t.Fatal("skipped closed local validation", index, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if index, err := ValidateWorkspaceIdentities(ctx, mixed); index != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(index, err)
	}
}

func TestWorkspaceMovedAndUnboundedIdentities(t *testing.T) {
	large := "A-" + strings.Repeat("9", 400)
	discovery := identityDiscovery(t, identityFragment("a.integration", "remaining", "A-000001", ""), identityFragment("b.integration", "remaining", large, "historical.unique"))
	index, err := ValidateWorkspaceIdentities(lockTestContext(t), discovery)
	if err != nil {
		t.Fatal(err)
	}
	location, ok := index.Point(mustIdentity(t, large))
	if !ok || location.File != "b.yaml" {
		t.Fatal("renumbered/truncated a moved origin identity", location, ok)
	}
	// This stage establishes uniqueness, not registered origins/counter bounds.
	// Both registered counters are intentionally still 1 in the synthetic input.
	if index.Coverage() != WorkspaceIdentitiesOnly || discovery.Snapshot().Index.Fragments[0].NextPointID.String() != "1" {
		t.Fatal("silently repaired counters or overstated coverage")
	}
}

func TestWorkspaceEmptyIdentitySets(t *testing.T) {
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n")
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	index, err := ValidateWorkspaceIdentities(lockTestContext(t), discovery)
	if err != nil || len(index.Snapshot().Points) != 0 || len(index.Snapshot().Integrations) != 0 || index.Coverage() != WorkspaceIdentitiesOnly {
		t.Fatal(index, err)
	}
	duplicateEmpty := identityDiscovery(t, identityFragment("same.integration", "", "", ""), identityFragment("same.integration", "", "", ""))
	if index, err := ValidateWorkspaceIdentities(lockTestContext(t), duplicateEmpty); index != nil || err == nil {
		t.Fatal("ignored integration identities because their point sets are empty", index, err)
	}
}
