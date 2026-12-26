package governance

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestOriginTransitionRenameMoveReopenAndAllocateBoundary(t *testing.T) {
	before := originsFor(t, originRegistration("a.yaml", "A", "10", "")+originRegistration("b.yaml", "B", "4", "library"), map[string]string{
		"a.yaml": identityFragment("a.integration", "implemented", "A-000001", "old.permanent"),
		"b.yaml": identityFragment("b.integration", "remaining", "B-000002", ""),
	})
	// Rename the origin file, reorder registrations, move both points, reopen A1,
	// and add a fresh ID exactly at the previous counter. No prefix follows the
	// point's destination and no original ID/legacy spelling is rewritten.
	b := identityFragment("b.integration", "partial", "A-000001", "old.permanent")
	b = strings.Replace(b, "    remaining: []", "    remaining:\n      - id: A-000010\n        description: Fresh point", 1)
	after := originsFor(t, originRegistration("b.yaml", "B", "4", "library")+originRegistration("renamed.yaml", "A", "11", ""), map[string]string{
		"renamed.yaml": identityFragment("a.integration", "remaining", "B-000002", ""), "b.yaml": b,
	})
	if err := ValidateOriginTransition(lockTestContext(t), before, after); err != nil {
		t.Fatal(err)
	}
	origin, known := after.Origin(mustIdentity(t, "A-000001"))
	if !known || origin.Fragment.Path != "renamed.yaml" || origin.Fragment.PointPrefix != "A" || origin.Fragment.NextPointID.String() != "11" {
		t.Fatal(origin, known)
	}
	if _, point, known := after.identities.Legacy("old.permanent"); !known || point.File != "b.yaml" || point.List != "partial" {
		t.Fatal(point, known)
	}
	// Comparing immutable snapshots has not rewritten either source model.
	if before.Snapshot().Origins[0].Fragment.Path != "a.yaml" || before.Snapshot().Origins[0].Fragment.NextPointID.String() != "10" {
		t.Fatal("transition mutates source")
	}
}

func TestOriginTransitionRejectsRegressionAndReissue(t *testing.T) {
	before := originsFor(t, originRegistration("a.yaml", "A", "10", ""), map[string]string{"a.yaml": identityFragment("a.integration", "remaining", "A-000001", "")})
	for _, tc := range []struct{ name, counter, id, message string }{
		{"counter-regression", "9", "A-000001", "cannot decrease"},
		{"reissue-gap", "10", "A-000009", "below previous next_point_id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := originsFor(t, originRegistration("a.yaml", "A", tc.counter, ""), map[string]string{"a.yaml": identityFragment("a.integration", "remaining", tc.id, "")})
			err := ValidateOriginTransition(lockTestContext(t), before, after)
			var diagnostic *Diagnostic
			if !errors.As(err, &diagnostic) || !strings.Contains(err.Error(), tc.message) {
				t.Fatal(err)
			}
		})
	}
	// A removed highest ID does not authorize resetting a retained empty origin.
	empty := originsFor(t, originRegistration("a.yaml", "A", "10", ""), map[string]string{"a.yaml": discoverySource("2")})
	low := originsFor(t, originRegistration("a.yaml", "A", "1", ""), map[string]string{"a.yaml": discoverySource("2")})
	if err := ValidateOriginTransition(lockTestContext(t), empty, low); err == nil || !strings.Contains(err.Error(), "cannot decrease") {
		t.Fatal(err)
	}
	reused := originsFor(t, originRegistration("a.yaml", "A", "10", ""), map[string]string{"a.yaml": identityFragment("a.integration", "remaining", "A-000001", "")})
	if err := ValidateOriginTransition(lockTestContext(t), empty, reused); err == nil || !strings.Contains(err.Error(), "cannot be reissued") {
		t.Fatal(err)
	}
	if err := ValidateOriginTransition(lockTestContext(t), before, empty); err != nil {
		t.Fatal("deletion counter was not preserved", err)
	}
}

func TestOriginTransitionRetainsRegistrationsAndLegacy(t *testing.T) {
	before := originsFor(t, originRegistration("a.yaml", "A", "10", ""), map[string]string{"a.yaml": identityFragment("a.integration", "remaining", "A-000001", "old.permanent")})
	replacement := originsFor(t, originRegistration("a.yaml", "NEW", "1", ""), map[string]string{"a.yaml": discoverySource("2")})
	if err := ValidateOriginTransition(lockTestContext(t), before, replacement); err == nil || !strings.Contains(err.Error(), "must be retained") {
		t.Fatal(err)
	}
	for _, legacy := range []string{"", "changed.alias"} {
		after := originsFor(t, originRegistration("renamed.yaml", "A", "10", "library"), map[string]string{"renamed.yaml": identityFragment("a.integration", "partial", "A-000001", legacy)})
		if err := ValidateOriginTransition(lockTestContext(t), before, after); err == nil || !strings.Contains(err.Error(), "retain its permanent legacy ID") {
			t.Fatal(err)
		}
	}
	after := originsFor(t, originRegistration("a.yaml", "A", "11", ""), map[string]string{"a.yaml": identityFragment("a.integration", "remaining", "A-000010", "old.permanent")})
	if err := ValidateOriginTransition(lockTestContext(t), before, after); err == nil || !strings.Contains(err.Error(), "cannot be reassigned") {
		t.Fatal(err)
	}
}

func TestOriginTransitionCoverageAndEmptyRegistry(t *testing.T) {
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n")
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := ValidateWorkspaceOrigins(lockTestContext(t), discovery)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateOriginTransition(lockTestContext(t), empty, empty); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []*WorkspaceOriginIndex{nil, {}} {
		if err := ValidateOriginTransition(lockTestContext(t), invalid, empty); !errors.Is(err, ErrOriginCoverage) {
			t.Fatal(err)
		}
		if err := ValidateOriginTransition(lockTestContext(t), empty, invalid); !errors.Is(err, ErrOriginCoverage) {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ValidateOriginTransition(ctx, empty, empty); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
