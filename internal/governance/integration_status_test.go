package governance

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
)

func TestIntegrationStatusCanonicalListMatrix(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		implemented, partial, remaining int
		status                          IntegrationStatus
		empty, unfinished               bool
	}{
		{"empty", 0, 0, 0, IntegrationPlanned, true, false},
		{"implemented", 2, 0, 0, IntegrationImplemented, false, false},
		{"remaining", 0, 0, 2, IntegrationPlanned, false, true},
		{"partial", 0, 2, 0, IntegrationPartial, false, true},
		{"implemented-remaining", 2, 0, 2, IntegrationPartial, false, true},
		{"implemented-partial", 2, 2, 0, IntegrationPartial, false, true},
		{"partial-remaining", 0, 2, 2, IntegrationPartial, false, true},
		{"all-states", 2, 2, 2, IntegrationPartial, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			summary := "Historical implementation prose is not state"
			integration := Integration{ID: "example.integration", Summary: &summary, Implemented: make([]WorkPoint, tc.implemented), Partial: make([]WorkPoint, tc.partial), Remaining: make([]WorkPoint, tc.remaining), Notes: []Note{{Kind: "status", Text: "Historical status must not override list membership"}}}
			state := deriveIntegrationState("example.yaml", LibraryScope, integration, integration)
			if state.Status != tc.status || state.UnfilteredStatus != tc.status || state.Empty != tc.empty || state.HasInScopePoints == tc.empty || state.HasUnfinishedWork() != tc.unfinished || !state.CountsInStatusTotals() || state.ImplementationScope != LibraryScope || state.ID != integration.ID {
				t.Fatal(state)
			}
			if !tc.empty {
				excluded := deriveIntegrationState("example.yaml", LibraryScope, integration, Integration{ID: integration.ID})
				if excluded.Status != IntegrationOutOfScope || excluded.Empty || excluded.HasInScopePoints || excluded.HasUnfinishedWork() || excluded.CountsInStatusTotals() || excluded.UnfilteredStatus != tc.status {
					t.Fatal(excluded)
				}
			}
		})
	}
	if (IntegrationState{}).CountsInStatusTotals() || (IntegrationState{}).HasUnfinishedWork() {
		t.Fatal("fabricated zero state as work")
	}
}

func TestIntegrationStatusesAfterVersionSelection(t *testing.T) {
	discovery := versionQueryDiscovery(t)
	before := discovery.Snapshot()
	for _, tc := range []struct {
		name     string
		filter   VersionFilter
		statuses []IntegrationStatus
	}{
		{"all", VersionFilter{}, []IntegrationStatus{IntegrationPartial, IntegrationPlanned, IntegrationPlanned, IntegrationImplemented, IntegrationPlanned}},
		{"exact-implemented", VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.2.0")}, []IntegrationStatus{IntegrationImplemented, IntegrationPlanned, IntegrationOutOfScope, IntegrationOutOfScope, IntegrationOutOfScope}},
		{"exact-remaining", VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.3.0")}, []IntegrationStatus{IntegrationPlanned, IntegrationPlanned, IntegrationOutOfScope, IntegrationOutOfScope, IntegrationOutOfScope}},
		{"exact-partial", VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.2.0-rc.1+one")}, []IntegrationStatus{IntegrationPartial, IntegrationPlanned, IntegrationOutOfScope, IntegrationOutOfScope, IntegrationOutOfScope}},
		{"cumulative", VersionFilter{Mode: CumulativeVersions, Version: targetVersion(t, "0.2.0")}, []IntegrationStatus{IntegrationPartial, IntegrationPlanned, IntegrationOutOfScope, IntegrationImplemented, IntegrationPlanned}},
		{"no-selected-work", VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "7.0.0")}, []IntegrationStatus{IntegrationOutOfScope, IntegrationPlanned, IntegrationOutOfScope, IntegrationOutOfScope, IntegrationOutOfScope}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			view, err := query.IntegrationStatuses(lockTestContext(t))
			if err != nil {
				t.Fatal(err)
			}
			ids := []string{"a.integration", "a.empty", "a.future", "b.integration", "b.override"}
			if len(view.Integrations) != len(tc.statuses) || !reflect.DeepEqual(view.Filter, query.Snapshot().Filter) {
				t.Fatal(view)
			}
			for i, state := range view.Integrations {
				if state.ID != ids[i] || state.Status != tc.statuses[i] {
					t.Fatal(state, tc.statuses)
				}
				if state.Status == IntegrationOutOfScope && (state.CountsInStatusTotals() || state.HasUnfinishedWork() || state.HasInScopePoints) {
					t.Fatal("excluded integration counted as planned work", state)
				}
				if i >= 3 && (state.ImplementationScope != LibraryScope || state.File != "b.yaml") {
					t.Fatal("guessed filename scope", state)
				}
			}
			empty := view.Integrations[1]
			if !empty.Empty || empty.HasInScopePoints || empty.HasUnfinishedWork() || empty.Status != IntegrationPlanned || !empty.CountsInStatusTotals() {
				t.Fatal("empty integration became unfinished work", empty)
			}
			if view.Integrations[0].UnfilteredStatus != IntegrationPartial {
				t.Fatal("lost baseline status")
			}
			if !reflect.DeepEqual(before, discovery.Snapshot()) || query.Coverage() != WorkspaceVersionSelectionOnly {
				t.Fatal("status persisted or changed source validation coverage")
			}
		})
	}
}

func TestIntegrationStatusViewsAreDetachedAndConcurrent(t *testing.T) {
	query, err := FilterWorkspaceVersions(lockTestContext(t), versionQueryDiscovery(t), VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.2.0")})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			view, err := query.IntegrationStatuses(lockTestContext(t))
			if err != nil {
				t.Error(err)
				return
			}
			view.Integrations[0].Status = IntegrationPlanned
			view.Integrations[0].ID = "changed"
			*view.Filter.Version = Version{}
		}()
	}
	wg.Wait()
	view, err := query.IntegrationStatuses(lockTestContext(t))
	if err != nil || view.Integrations[0].Status != IntegrationImplemented || view.Integrations[0].ID != "a.integration" || view.Filter.Version.String() != "0.2.0" {
		t.Fatal(view, err)
	}
}

func TestIntegrationStatusRequiresValidatedQueryAndHandlesEmptyRegistry(t *testing.T) {
	for _, query := range []*WorkspaceVersionQuery{nil, {}, {integrity: &WorkspaceIntegrity{}}} {
		view, err := query.IntegrationStatuses(lockTestContext(t))
		if !errors.Is(err, ErrVersionQueryRequired) || view.Integrations != nil {
			t.Fatal(view, err)
		}
	}
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n")
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	view, err := query.IntegrationStatuses(lockTestContext(t))
	if err != nil || view.Integrations == nil || len(view.Integrations) != 0 || view.Filter.Mode != AllVersions {
		t.Fatal(view, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if view, err := query.IntegrationStatuses(ctx); !errors.Is(err, context.Canceled) || view.Integrations != nil {
		t.Fatal(view, err)
	}
}
