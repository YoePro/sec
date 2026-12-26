package governance

import (
	"context"
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"
)

func assertChecklistStatistics(t *testing.T, actual ChecklistStatistics, implemented, partial, remaining int) {
	t.Helper()
	total := implemented + partial + remaining
	if actual.Total != total || actual.Implemented.Count != implemented || actual.Partial.Count != partial || actual.Remaining.Count != remaining {
		t.Fatal(actual, implemented, partial, remaining)
	}
	for _, metric := range []StatisticsMetric{actual.Implemented, actual.Partial, actual.Remaining} {
		expected := 0.0
		if total > 0 {
			expected = float64(metric.Count) / float64(total) * 100
		}
		if math.IsNaN(metric.Percentage) || math.IsInf(metric.Percentage, 0) || math.Abs(metric.Percentage-expected) > 1e-10 {
			t.Fatal("invalid or incorrectly aggregated percentage", metric, expected)
		}
	}
}

func TestDetailedStatisticsScopesCountsAndActivePoints(t *testing.T) {
	query, err := FilterWorkspaceVersions(lockTestContext(t), versionQueryDiscovery(t), VersionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	before := query.Snapshot()
	for _, tc := range []struct {
		name                                   string
		scope                                  StatisticsScope
		files, implemented, partial, remaining int
	}{
		{"default-compiler", "", 1, 1, 1, 4}, {"compiler", CompilerStatistics, 1, 1, 1, 4}, {"library", LibraryStatistics, 1, 1, 0, 1}, {"all", AllStatistics, 2, 2, 1, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := query.DetailedStatistics(lockTestContext(t), tc.scope)
			if err != nil || report.Coverage() != WorkspaceDetailedStatisticsOnly {
				t.Fatal(report, err)
			}
			data := report.Snapshot()
			if data.SchemaVersion != 1 || data.GovernanceSchemaVersion != SchemaV2 || data.Kind != "governance-detailed-statistics" || data.Filter.Mode != AllVersions || data.Filter.Version != nil || !data.LibraryExcludedFromCompilerTotals || len(data.Files) != tc.files || data.Totals.Selected.Files != tc.files {
				t.Fatal(data)
			}
			assertChecklistStatistics(t, data.Totals.Selected.Points, tc.implemented, tc.partial, tc.remaining)
			assertChecklistStatistics(t, data.Totals.Compiler.Points, 1, 1, 4)
			assertChecklistStatistics(t, data.Totals.Library.Points, 1, 0, 1)
			if data.Totals.Compiler.Integrations.Records != 3 || data.Totals.Compiler.Integrations.Empty != 1 || data.Totals.Compiler.Integrations.WithUnfinishedWork != 2 || data.Totals.Library.Integrations.Records != 2 {
				t.Fatal(data.Totals)
			}
			for _, file := range data.Files {
				if tc.scope == LibraryStatistics && file.ImplementationScope != LibraryScope {
					t.Fatal("compiler file leaked into library view")
				}
				if tc.scope != AllStatistics && tc.scope != LibraryStatistics && file.ImplementationScope != CompilerScope {
					t.Fatal("library file leaked into compiler view")
				}
				ids := []string{}
				for _, integration := range file.Integrations {
					assertChecklistStatistics(t, integration.Points, integration.Points.Implemented.Count, integration.Points.Partial.Count, integration.Points.Remaining.Count)
					for _, point := range integration.ActivePoints {
						ids = append(ids, point.ID)
						if point.EffectiveTargetVersion == "" || point.TargetSource == "" {
							t.Fatal("lost resolved target", point)
						}
					}
				}
				if file.File == "a.yaml" {
					assertChecklistStatistics(t, file.Summary.Points, 1, 1, 4)
					if !reflect.DeepEqual(ids, []string{"A-000001", "A-000002", "A-000003", "A-000004", "A-000005", "A-000006"}) {
						t.Fatal(ids)
					}
					point := file.Integrations[0].ActivePoints[0]
					if point.EffectiveTargetVersion != "0.2.0" || point.ImplementedIn == nil || *point.ImplementedIn != "9.0.0" || point.State != "implemented" {
						t.Fatal("history conflated with target", point)
					}
					if file.Integrations[0].ActivePoints[2].ImplementedIn != nil {
						t.Fatal("invented historical version")
					}
				} else if file.File != "b.yaml" || !reflect.DeepEqual(ids, []string{"B-000001", "B-000002"}) {
					t.Fatal(file.File, ids)
				}
			}
		})
	}
	if !reflect.DeepEqual(before, query.Snapshot()) {
		t.Fatal("statistics mutated source/query")
	}
}

func TestDetailedStatisticsFilterBeforeTotalsAndEmptyDistinctions(t *testing.T) {
	query, err := FilterWorkspaceVersions(lockTestContext(t), versionQueryDiscovery(t), VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.2.0")})
	if err != nil {
		t.Fatal(err)
	}
	report, err := query.DetailedStatistics(lockTestContext(t), AllStatistics)
	if err != nil {
		t.Fatal(err)
	}
	data := report.Snapshot()
	assertChecklistStatistics(t, data.Totals.Selected.Points, 1, 0, 0)
	assertChecklistStatistics(t, data.Totals.Selected.UnfilteredPoints, 2, 1, 5)
	assertChecklistStatistics(t, data.Totals.Library.Points, 0, 0, 0)
	assertChecklistStatistics(t, data.Totals.Library.UnfilteredPoints, 1, 0, 1)
	statuses := data.Totals.Selected.Integrations
	if statuses.Records != 5 || statuses.Total != 2 || statuses.Implemented != 1 || statuses.Planned != 1 || statuses.Partial != 0 || statuses.OutOfScope != 3 || statuses.Empty != 1 || statuses.WithUnfinishedWork != 0 {
		t.Fatal(statuses)
	}
	empty, excluded := data.Files[0].Integrations[1], data.Files[0].Integrations[2]
	if !empty.Empty || empty.HasUnfinishedWork || empty.Status != IntegrationPlanned || !empty.CountsInStatusTotals || excluded.Empty || excluded.CountsInStatusTotals || excluded.HasUnfinishedWork || excluded.Status != IntegrationOutOfScope {
		t.Fatal(empty, excluded)
	}
	if len(empty.ActivePoints) != 0 || empty.ActivePoints == nil || excluded.ActivePoints == nil || len(excluded.ActivePoints) != 0 {
		t.Fatal("invalid empty arrays")
	}
	if data.Filter.Mode != ExactVersion || data.Filter.Version == nil || *data.Filter.Version != "0.2.0" {
		t.Fatal(data.Filter)
	}
}

func TestDetailedStatisticsRegistrationScopeWithoutFilenameGuess(t *testing.T) {
	discovery := originDiscovery(t, originRegistration("stdlib.yaml", "C", "2", "")+originRegistration("custom.yaml", "L", "2", "library"), map[string]string{
		"stdlib.yaml": identityFragment("compiler.integration", "implemented", "C-000001", ""),
		"custom.yaml": identityFragment("library.integration", "remaining", "L-000001", ""),
	})
	query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	report, err := query.DetailedStatistics(lockTestContext(t), "")
	if err != nil {
		t.Fatal(err)
	}
	data := report.Snapshot()
	if len(data.Files) != 1 || data.Files[0].File != "stdlib.yaml" || data.Files[0].ImplementationScope != CompilerScope {
		t.Fatal(data.Files)
	}
	assertChecklistStatistics(t, data.Totals.Selected.Points, 1, 0, 0)
	assertChecklistStatistics(t, data.Totals.Library.Points, 0, 0, 1)
}

func TestDetailedStatisticsEmptyInvalidCancelledAndDetached(t *testing.T) {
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
	report, err := query.DetailedStatistics(lockTestContext(t), AllStatistics)
	if err != nil || report.Snapshot().Files == nil || len(report.Snapshot().Files) != 0 {
		t.Fatal(report, err)
	}
	assertChecklistStatistics(t, report.Snapshot().Totals.Selected.Points, 0, 0, 0)
	if report, err := query.DetailedStatistics(lockTestContext(t), "unknown"); report != nil || err == nil {
		t.Fatal(report, err)
	}
	for _, query := range []*WorkspaceVersionQuery{nil, {}} {
		if report, err := query.DetailedStatistics(lockTestContext(t), ""); report != nil || !errors.Is(err, ErrVersionQueryRequired) {
			t.Fatal(report, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if report, err := query.DetailedStatistics(ctx, ""); report != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(report, err)
	}
	query, err = FilterWorkspaceVersions(lockTestContext(t), versionQueryDiscovery(t), VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "0.2.0")})
	if err != nil {
		t.Fatal(err)
	}
	report, err = query.DetailedStatistics(lockTestContext(t), AllStatistics)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data := report.Snapshot()
			*data.Filter.Version = "changed"
			data.Files[0].Integrations[0].ActivePoints[0].ID = "changed"
			*data.Files[0].Integrations[0].ActivePoints[0].ImplementedIn = "changed"
			data.Totals.Compiler.Points.Total = 999
		}()
	}
	wg.Wait()
	data := report.Snapshot()
	if *data.Filter.Version != "0.2.0" || data.Files[0].Integrations[0].ActivePoints[0].ID != "A-000001" || *data.Files[0].Integrations[0].ActivePoints[0].ImplementedIn != "9.0.0" || data.Totals.Compiler.Points.Total != 1 {
		t.Fatal("report snapshots alias internal/source data")
	}
}

func TestDetailedStatisticsLibraryOnlyDefaultExcludesLibraryRows(t *testing.T) {
	discovery := originDiscovery(t, originRegistration("ordinary.yaml", "L", "2", "library"), map[string]string{"ordinary.yaml": identityFragment("library.integration", "remaining", "L-000001", "")})
	query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	report, err := query.DetailedStatistics(lockTestContext(t), "")
	if err != nil {
		t.Fatal(err)
	}
	data := report.Snapshot()
	if data.Scope != CompilerStatistics || data.Files == nil || len(data.Files) != 0 || data.Totals.Selected.Files != 0 || data.Totals.Compiler.Files != 0 || data.Totals.Library.Files != 1 {
		t.Fatal(data)
	}
	assertChecklistStatistics(t, data.Totals.Selected.Points, 0, 0, 0)
	assertChecklistStatistics(t, data.Totals.Library.Points, 0, 0, 1)
}
