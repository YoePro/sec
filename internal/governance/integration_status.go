package governance

import (
	"context"
	"errors"
)

var ErrVersionQueryRequired = errors.New("integration status requires a validated workspace version query")

type IntegrationStatus string

const (
	IntegrationImplemented IntegrationStatus = "implemented"
	IntegrationPartial     IntegrationStatus = "partial"
	IntegrationPlanned     IntegrationStatus = "planned"
	IntegrationOutOfScope  IntegrationStatus = "out-of-scope"
)

// IntegrationState is derived query output, never a persisted status or second
// point-state model. Empty refers to the original integration, not the filtered
// lists. HasInScopePoints and UnfilteredStatus preserve that distinction.
// Contract: governance/governance-schema-v2.md §6.2.
type IntegrationState struct {
	File, ID                 string
	ImplementationScope      ImplementationScope
	Status, UnfilteredStatus IntegrationStatus
	Empty, HasInScopePoints  bool
}

// CountsInStatusTotals excludes out-of-scope integrations rather than counting
// them as planned work. Originally empty integrations retain their planned
// status per the contract; HasUnfinishedWork remains false for them.
func (state IntegrationState) CountsInStatusTotals() bool {
	return state.Status == IntegrationImplemented || state.Status == IntegrationPartial || state.Status == IntegrationPlanned
}

// HasUnfinishedWork never classifies an empty/filtered-out integration as work
// remaining; it does not conflate partial points with the remaining point list.
func (state IntegrationState) HasUnfinishedWork() bool {
	return state.HasInScopePoints && (state.Status == IntegrationPartial || state.Status == IntegrationPlanned)
}

type IntegrationStatusView struct {
	Filter       VersionFilter
	Integrations []IntegrationState
}

// IntegrationStatuses derives status only after validated version selection.
// Canonical list membership is the sole source. Empty integrations stay planned
// with Empty=true; nonempty integrations with no selected points are out of
// scope. Historical evidence/implemented_in, blockers and priority do not alter
// status. The result retains filter/scope provenance and deterministic order.
// No data is written and no counts/percentages/report totals are aggregated.
// Contract: governance/governance-schema-v2.md §§6.1–6.2,9.
func (query *WorkspaceVersionQuery) IntegrationStatuses(ctx context.Context) (IntegrationStatusView, error) {
	if err := ctx.Err(); err != nil {
		return IntegrationStatusView{}, err
	}
	if query == nil || query.integrity == nil || query.integrity.Coverage() != WorkspaceIntegrityOnly {
		return IntegrationStatusView{}, ErrVersionQueryRequired
	}
	view := IntegrationStatusView{Filter: cloneRecord(query.data.Filter), Integrations: []IntegrationState{}}
	for _, fragment := range query.data.Fragments {
		for i, selected := range fragment.Selected.Integrations {
			if err := ctx.Err(); err != nil {
				return IntegrationStatusView{}, err
			}
			original := fragment.Unfiltered.Integrations[i]
			view.Integrations = append(view.Integrations, deriveIntegrationState(fragment.Registration.Path, fragment.Registration.ImplementationScope, original, selected))
		}
	}
	if err := ctx.Err(); err != nil {
		return IntegrationStatusView{}, err
	}
	return view, nil
}

// deriveIntegrationState distinguishes original emptiness from absence caused
// by the version filter. It never uses metadata records as work points.
// Contract: governance/governance-schema-v2.md §6.2 (status table).
func deriveIntegrationState(file string, scope ImplementationScope, original, selected Integration) IntegrationState {
	state := IntegrationState{File: file, ID: original.ID, ImplementationScope: scope, Empty: !integrationHasPoints(original), HasInScopePoints: integrationHasPoints(selected), UnfilteredStatus: statusFromLists(original)}
	if !state.Empty && !state.HasInScopePoints {
		state.Status = IntegrationOutOfScope
	} else {
		state.Status = statusFromLists(selected)
	}
	return state
}

func integrationHasPoints(integration Integration) bool {
	return len(integration.Implemented) > 0 || len(integration.Partial) > 0 || len(integration.Remaining) > 0
}

// statusFromLists implements the four canonical cases independently of version
// selection; the caller separately handles a nonempty out-of-scope source.
// Contract: governance/governance-schema-v2.md §6.2 (status table).
func statusFromLists(integration Integration) IntegrationStatus {
	if len(integration.Partial) > 0 || (len(integration.Implemented) > 0 && len(integration.Remaining) > 0) {
		return IntegrationPartial
	}
	if len(integration.Implemented) > 0 {
		return IntegrationImplemented
	}
	return IntegrationPlanned
}
