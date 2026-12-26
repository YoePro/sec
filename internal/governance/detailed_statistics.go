package governance

import (
	"context"
	"fmt"
)

type checklistCounts struct{ implemented, partial, remaining int }

func countIntegrationPoints(integration Integration) checklistCounts {
	return checklistCounts{len(integration.Implemented), len(integration.Partial), len(integration.Remaining)}
}
func (counts *checklistCounts) add(other checklistCounts) {
	counts.implemented += other.implemented
	counts.partial += other.partial
	counts.remaining += other.remaining
}
func (counts checklistCounts) statistics() ChecklistStatistics {
	total := counts.implemented + counts.partial + counts.remaining
	metric := func(count int) StatisticsMetric {
		percentage := 0.0
		if total > 0 {
			percentage = float64(count) / float64(total) * 100
		}
		return StatisticsMetric{Count: count, Percentage: percentage}
	}
	return ChecklistStatistics{Total: total, Implemented: metric(counts.implemented), Partial: metric(counts.partial), Remaining: metric(counts.remaining)}
}

type statisticsAccumulator struct {
	files                                int
	points, unfiltered                   checklistCounts
	integrations, unfilteredIntegrations IntegrationStatusTotals
}

func (counts *IntegrationStatusTotals) add(state IntegrationState) {
	counts.Records++
	if state.CountsInStatusTotals() {
		counts.Total++
	}
	switch state.Status {
	case IntegrationImplemented:
		counts.Implemented++
	case IntegrationPartial:
		counts.Partial++
	case IntegrationPlanned:
		counts.Planned++
	case IntegrationOutOfScope:
		counts.OutOfScope++
	}
	if state.Empty {
		counts.Empty++
	}
	if state.HasUnfinishedWork() {
		counts.WithUnfinishedWork++
	}
}
func (counts *IntegrationStatusTotals) merge(other IntegrationStatusTotals) {
	counts.Records += other.Records
	counts.Total += other.Total
	counts.Implemented += other.Implemented
	counts.Partial += other.Partial
	counts.Planned += other.Planned
	counts.OutOfScope += other.OutOfScope
	counts.Empty += other.Empty
	counts.WithUnfinishedWork += other.WithUnfinishedWork
}
func (accumulator *statisticsAccumulator) add(other statisticsAccumulator) {
	accumulator.files += other.files
	accumulator.points.add(other.points)
	accumulator.unfiltered.add(other.unfiltered)
	accumulator.integrations.merge(other.integrations)
	accumulator.unfilteredIntegrations.merge(other.unfilteredIntegrations)
}
func (accumulator statisticsAccumulator) summary() StatisticsSummary {
	return StatisticsSummary{Files: accumulator.files, Points: accumulator.points.statistics(), UnfilteredPoints: accumulator.unfiltered.statistics(), Integrations: accumulator.integrations, UnfilteredIntegrations: accumulator.unfilteredIntegrations}
}

// DetailedStatistics aggregates only canonical selected lists, after the shared
// target filter and status derivation. Unfiltered baselines remain separate.
// Default scope is compiler; library/all views are explicit. Scope follows the
// registration, and libraries never enter compiler totals, even in an all view.
// No YAML/filesystem data is reread and no integration status is reimplemented.
// Contract: governance/governance-schema-v2.md §§6.1–6.2,9.
func (query *WorkspaceVersionQuery) DetailedStatistics(ctx context.Context, scope StatisticsScope) (*DetailedStatistics, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if scope == "" {
		scope = CompilerStatistics
	}
	if scope != CompilerStatistics && scope != LibraryStatistics && scope != AllStatistics {
		return nil, &Diagnostic{Field: "scope", Message: "statistics scope must be compiler, library or all"}
	}
	statuses, err := query.IntegrationStatuses(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]IntegrationState{}
	for _, state := range statuses.Integrations {
		byID[state.ID] = state
	}
	data := DetailedStatisticsReport{SchemaVersion: 1, GovernanceSchemaVersion: SchemaV2, Kind: "governance-detailed-statistics", Coverage: WorkspaceDetailedStatisticsOnly, Scope: scope, Filter: StatisticsVersionFilter{Mode: statuses.Filter.Mode}, LibraryExcludedFromCompilerTotals: true, Files: []FileStatistics{}}
	if statuses.Filter.Version != nil {
		text := statuses.Filter.Version.String()
		data.Filter.Version = &text
	}
	var compiler, library, selectedTotals statisticsAccumulator
	for _, fragment := range query.data.Fragments {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, counts, err := query.collectFileStatistics(ctx, fragment, byID)
		if err != nil {
			return nil, err
		}
		if fragment.Registration.ImplementationScope == LibraryScope {
			library.add(counts)
		} else {
			compiler.add(counts)
		}
		if scope == AllStatistics || string(scope) == string(fragment.Registration.ImplementationScope) {
			data.Files = append(data.Files, file)
			selectedTotals.add(counts)
		}
	}
	data.Totals.Selected = selectedTotals.summary()
	data.Totals.Compiler = compiler.summary()
	data.Totals.Library = library.summary()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &DetailedStatistics{source: query, data: data}, nil
}

func (query *WorkspaceVersionQuery) collectFileStatistics(ctx context.Context, fragment VersionFragmentSelection, byID map[string]IntegrationState) (FileStatistics, statisticsAccumulator, error) {
	file := FileStatistics{File: fragment.Registration.Path, ImplementationScope: fragment.Registration.ImplementationScope, Integrations: []IntegrationStatistics{}}
	counts := statisticsAccumulator{files: 1}
	for i, integration := range fragment.Selected.Integrations {
		if err := ctx.Err(); err != nil {
			return FileStatistics{}, statisticsAccumulator{}, err
		}
		state := byID[integration.ID]
		original := fragment.Unfiltered.Integrations[i]
		currentCounts, originalCounts := countIntegrationPoints(integration), countIntegrationPoints(original)
		counts.points.add(currentCounts)
		counts.unfiltered.add(originalCounts)
		counts.integrations.add(state)
		baseline := state
		baseline.Status = state.UnfilteredStatus
		baseline.HasInScopePoints = !state.Empty
		counts.unfilteredIntegrations.add(baseline)
		row := IntegrationStatistics{ID: state.ID, Status: state.Status, UnfilteredStatus: state.UnfilteredStatus, Empty: state.Empty, HasInScopePoints: state.HasInScopePoints, HasUnfinishedWork: state.HasUnfinishedWork(), CountsInStatusTotals: state.CountsInStatusTotals(), Points: currentCounts.statistics(), UnfilteredPoints: originalCounts.statistics(), ActivePoints: []ActivePointStatistics{}}
		for _, group := range []struct {
			name   string
			points []WorkPoint
		}{{"implemented", integration.Implemented}, {"partial", integration.Partial}, {"remaining", integration.Remaining}} {
			for _, point := range group.points {
				if err := ctx.Err(); err != nil {
					return FileStatistics{}, statisticsAccumulator{}, err
				}
				target, known := query.EffectiveTargetOf(point.ID)
				if !known {
					return FileStatistics{}, statisticsAccumulator{}, fmt.Errorf("missing validated effective target for %s", point.ID)
				}
				detail := ActivePointStatistics{ID: point.ID.String(), State: group.name, Description: point.Description, EffectiveTargetVersion: target.Version.String(), TargetSource: target.Source}
				if point.ImplementedIn != nil {
					text := point.ImplementedIn.String()
					detail.ImplementedIn = &text
				}
				row.ActivePoints = append(row.ActivePoints, detail)
			}
		}
		file.Integrations = append(file.Integrations, row)
	}
	file.Summary = counts.summary()
	return file, counts, nil
}
