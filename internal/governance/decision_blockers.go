package governance

import (
	"context"
	"fmt"
)

const WorkspaceDecisionBlockersOnly Coverage = "workspace-decision-blockers-only"

type PointDecisionBlocker struct {
	PointID       string              `json:"point_id"`
	PointState    string              `json:"point_state"`
	File          string              `json:"file"`
	Line          int                 `json:"line"`
	Field         string              `json:"field"`
	IntegrationID string              `json:"integration_id"`
	Scope         ImplementationScope `json:"implementation_scope"`
	Decision      DecisionLookup      `json:"decision"`
	Unresolved    bool                `json:"unresolved"`
}

type HistoricalDecisionReference struct {
	ID             string              `json:"id"`
	Subject        *string             `json:"subject,omitempty"`
	RecordedStatus *string             `json:"recorded_status,omitempty"`
	File           string              `json:"file"`
	Line           int                 `json:"line"`
	Field          string              `json:"field"`
	IntegrationID  string              `json:"integration_id"`
	Scope          ImplementationScope `json:"implementation_scope"`
}

type DecisionBlockerReport struct {
	SchemaVersion                  int                           `json:"schema_version"`
	GovernanceSchemaVersion        SchemaVersion                 `json:"governance_schema_version"`
	Coverage                       Coverage                      `json:"coverage"`
	ArchivePresent                 bool                          `json:"archive_present"`
	ReferencesValid                bool                          `json:"references_valid"`
	AllBlockersResolved            bool                          `json:"all_blockers_resolved"`
	ReadinessEvaluated             bool                          `json:"readiness_evaluated"`
	ActiveReferences               int                           `json:"active_references"`
	ArchivedReferences             int                           `json:"archived_references"`
	UnknownReferences              int                           `json:"unknown_references"`
	UnresolvedReferences           int                           `json:"unresolved_references"`
	PointsWithUnresolvedReferences int                           `json:"points_with_unresolved_references"`
	Blockers                       []PointDecisionBlocker        `json:"blockers"`
	HistoricalReferences           []HistoricalDecisionReference `json:"historical_references"`
}

// CheckWorkspaceDecisionBlockers validates complete workspace integrity before
// resolving canonical point blocked_by_decisions lists. Only archive membership
// resolves a blocker; active and unknown references stay unresolved. Every point
// state and scope is reported, without reopening history or calculating readiness.
// Contextual design_decisions.references remain verbatim history and never enter
// blocker counts or reference-validity checks. Reports and lookup records are
// detached. Contract: governance/governance-schema-v2.md §§6.3,7,9.
func CheckWorkspaceDecisionBlockers(ctx context.Context, discovery *WorkspaceDiscovery, registers *DecisionRegisters) (DecisionBlockerReport, error) {
	if _, err := ValidateWorkspaceIntegrity(ctx, discovery); err != nil {
		return DecisionBlockerReport{}, err
	}
	if registers.Coverage() != DecisionRegistersOnly {
		return DecisionBlockerReport{}, fmt.Errorf("validated decision registers are required")
	}
	report := DecisionBlockerReport{SchemaVersion: 1, GovernanceSchemaVersion: SchemaV2, Coverage: WorkspaceDecisionBlockersOnly, ArchivePresent: registers.archive != nil, ReferencesValid: true, AllBlockersResolved: true, Blockers: []PointDecisionBlocker{}, HistoricalReferences: []HistoricalDecisionReference{}}
	unresolvedPoints := map[string]bool{}
	for _, source := range discovery.data.Fragments {
		if err := ctx.Err(); err != nil {
			return DecisionBlockerReport{}, err
		}
		document, err := ParseYAML(source.Registration.Path, source.Source)
		if err != nil {
			return DecisionBlockerReport{}, err
		}
		for i, node := range mappingNodeValue(document.Root, "integrations").Content {
			owner := mappingNodeValue(node, "id").Value
			base := fmt.Sprintf("integrations[%d]", i+1)
			history := mappingNodeValue(node, "design_decisions")
			if history != nil {
				references := mappingNodeValue(history, "references")
				if references != nil {
					for j, record := range references.Content {
						reference, err := decodeRecord[DecisionReference](source.Registration.Path, record, fmt.Sprintf("%s.design_decisions.references[%d]", base, j+1))
						if err != nil {
							return DecisionBlockerReport{}, err
						}
						report.HistoricalReferences = append(report.HistoricalReferences, HistoricalDecisionReference{ID: reference.ID, Subject: reference.Subject, RecordedStatus: reference.RecordedStatus, File: source.Registration.Path, Line: mappingNodeValue(record, "id").Line, Field: fmt.Sprintf("%s.design_decisions.references[%d]", base, j+1), IntegrationID: owner, Scope: source.Registration.ImplementationScope})
					}
				}
			}
			for _, state := range []string{"implemented", "partial", "remaining"} {
				for j, point := range mappingNodeValue(node, state).Content {
					id := mappingNodeValue(point, "id").Value
					blockers := mappingNodeValue(point, "blocked_by_decisions")
					if blockers == nil {
						continue
					}
					for k, blocker := range blockers.Content {
						resolution, err := registers.Lookup(DecisionID(blocker.Value))
						if err != nil {
							return DecisionBlockerReport{}, err
						}
						unresolved := resolution.Membership != DecisionArchived
						report.Blockers = append(report.Blockers, PointDecisionBlocker{PointID: id, PointState: state, File: source.Registration.Path, Line: blocker.Line, Field: fmt.Sprintf("%s.%s[%d].blocked_by_decisions[%d]", base, state, j+1, k+1), IntegrationID: owner, Scope: source.Registration.ImplementationScope, Decision: resolution, Unresolved: unresolved})
						switch resolution.Membership {
						case DecisionActive:
							report.ActiveReferences++
						case DecisionArchived:
							report.ArchivedReferences++
						case DecisionUnknown:
							report.UnknownReferences++
							report.ReferencesValid = false
						}
						if unresolved {
							report.UnresolvedReferences++
							report.AllBlockersResolved = false
							unresolvedPoints[id] = true
						}
					}
				}
			}
		}
	}
	report.PointsWithUnresolvedReferences = len(unresolvedPoints)
	if err := ctx.Err(); err != nil {
		return DecisionBlockerReport{}, err
	}
	return report, nil
}
