package governance

import (
	"context"
	"fmt"
	"time"
)

type readinessPoint struct {
	point                    WorkPoint
	state, file, integration string
	scope                    ImplementationScope
}

func visitWorkPoints(fragment FragmentSnapshot, visit func(Integration, string, WorkPoint)) {
	for _, integration := range fragment.Integrations {
		for _, group := range []struct {
			state  string
			points []WorkPoint
		}{{"implemented", integration.Implemented}, {"partial", integration.Partial}, {"remaining", integration.Remaining}} {
			for _, point := range group.points {
				visit(integration, group.state, point)
			}
		}
	}
}
func readinessPoints(query *WorkspaceVersionQuery) map[string]readinessPoint {
	points := map[string]readinessPoint{}
	for _, fragment := range query.data.Fragments {
		visitWorkPoints(fragment.Unfiltered, func(integration Integration, state string, point WorkPoint) {
			points[point.ID.String()] = readinessPoint{point, state, fragment.Registration.Path, integration.ID, fragment.Registration.ImplementationScope}
		})
	}
	return points
}

type ReadinessReason struct {
	Kind            string `json:"kind"`
	Reference       string `json:"reference,omitempty"`
	State           string `json:"state,omitempty"`
	EffectiveTarget string `json:"effective_target,omitempty"`
	FutureTarget    bool   `json:"future_target,omitempty"`
	Claim           *Claim `json:"claim,omitempty"`
}
type ReadyPoint struct {
	ID                 string              `json:"id"`
	File               string              `json:"file"`
	Integration        string              `json:"integration"`
	Scope              ImplementationScope `json:"implementation_scope"`
	State              string              `json:"state"`
	EffectiveTarget    string              `json:"effective_target"`
	Priority           Priority            `json:"priority"`
	Ready              bool                `json:"ready"`
	Reasons            []ReadinessReason   `json:"reasons"`
	FutureDependencies []string            `json:"future_dependencies"`
}
type ReadinessReport struct {
	SchemaVersion  int               `json:"schema_version"`
	Coverage       string            `json:"coverage"`
	ObservedAt     string            `json:"observed_at"`
	Scope          StatisticsScope   `json:"scope"`
	FilterMode     VersionFilterMode `json:"filter_mode"`
	FilterVersion  string            `json:"filter_version,omitempty"`
	ArchivePresent bool              `json:"archive_present"`
	Ready          int               `json:"ready"`
	Blocked        int               `json:"blocked"`
	Points         []ReadyPoint      `json:"points"`
}

// ComputeReadiness combines existing complete version/dependency validation,
// paired decision membership and explicit operational snapshots. Filtering never
// hides a dependency. Historical metadata and recorded MD status are not proof.
// A future dependency is reported even when it has already been implemented.
// Contract: governance/governance-schema-v2.md §§6.1–6.3,7–9.
func ComputeReadiness(ctx context.Context, query *WorkspaceVersionQuery, registers *DecisionRegisters, claims *ClaimState, now time.Time, scope StatisticsScope) (ReadinessReport, error) {
	if query.Coverage() != WorkspaceVersionSelectionOnly || registers.Coverage() != DecisionRegistersOnly || claims == nil || !claims.valid {
		return ReadinessReport{}, fmt.Errorf("complete workspace, decision and claim validation is required for readiness")
	}
	if err := validClaimClock(now); err != nil {
		return ReadinessReport{}, err
	}
	if scope == "" {
		scope = CompilerStatistics
	}
	if scope != CompilerStatistics && scope != LibraryStatistics && scope != AllStatistics {
		return ReadinessReport{}, fmt.Errorf("unknown scope %q", scope)
	}
	report := ReadinessReport{SchemaVersion: 1, Coverage: "workspace-readiness-only", ObservedAt: now.UTC().Format(time.RFC3339Nano), Scope: scope, FilterMode: query.data.Filter.Mode, ArchivePresent: registers.archive != nil, Points: []ReadyPoint{}}
	if query.data.Filter.Version != nil {
		report.FilterVersion = query.data.Filter.Version.String()
	}
	all := readinessPoints(query)
	live := map[string]Claim{}
	for _, claim := range claims.records {
		if claimActive(claim, now) {
			live[claim.PointID] = claim
		}
	}
	for _, fragment := range query.data.Fragments {
		if err := ctx.Err(); err != nil {
			return ReadinessReport{}, err
		}
		if scope != AllStatistics && string(scope) != string(fragment.Registration.ImplementationScope) {
			continue
		}
		visitWorkPoints(fragment.Selected, func(integration Integration, state string, point WorkPoint) {
			target := query.targets[point.ID]
			row := ReadyPoint{ID: point.ID.String(), File: fragment.Registration.Path, Integration: integration.ID, Scope: fragment.Registration.ImplementationScope, State: state, EffectiveTarget: target.Version.String(), Priority: point.EffectivePriority(), Reasons: []ReadinessReason{}, FutureDependencies: []string{}}
			if state == "implemented" {
				row.Reasons = append(row.Reasons, ReadinessReason{Kind: "implemented"})
			}
			for _, id := range point.DependsOn {
				dependency := all[id.String()]
				depTarget := query.targets[id]
				future := compareKnownVersionPrecedence(depTarget.Version, target.Version) > 0
				if future {
					row.FutureDependencies = append(row.FutureDependencies, id.String())
				}
				if dependency.state != "implemented" {
					row.Reasons = append(row.Reasons, ReadinessReason{Kind: "dependency", Reference: id.String(), State: dependency.state, EffectiveTarget: depTarget.Version.String(), FutureTarget: future})
				}
			}
			for _, id := range point.BlockedByDecisions {
				lookup, _ := registers.Lookup(id)
				if lookup.Membership != DecisionArchived {
					row.Reasons = append(row.Reasons, ReadinessReason{Kind: "decision", Reference: string(id), State: string(lookup.Membership)})
				}
			}
			if claim, ok := live[row.ID]; ok {
				row.Reasons = append(row.Reasons, ReadinessReason{Kind: "claim", Claim: &claim})
			}
			row.Ready = len(row.Reasons) == 0
			if row.Ready {
				report.Ready++
			} else {
				report.Blocked++
			}
			report.Points = append(report.Points, row)
		})
	}
	return report, ctx.Err()
}
