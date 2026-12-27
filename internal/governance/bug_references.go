package governance

import (
	"context"
	"fmt"

	"gopkg.in/yaml.v3"
)

const WorkspaceBugReferencesOnly Coverage = "workspace-bug-references-only"

type BugReferenceState string

const (
	BugReferenceVerified     BugReferenceState = "verified"
	BugReferenceBroken       BugReferenceState = "broken"
	BugReferenceUnverifiable BugReferenceState = "unverifiable"
)

type BugReference struct {
	ID            BugID               `json:"id"`
	File          string              `json:"file"`
	Line          int                 `json:"line"`
	Field         string              `json:"field"`
	IntegrationID string              `json:"integration_id"`
	PointID       string              `json:"point_id,omitempty"`
	Scope         ImplementationScope `json:"implementation_scope"`
	State         BugReferenceState   `json:"state"`
}

type BugReferenceReport struct {
	SchemaVersion           int                 `json:"schema_version"`
	GovernanceSchemaVersion SchemaVersion       `json:"governance_schema_version"`
	Coverage                Coverage            `json:"coverage"`
	Verified                bool                `json:"verified"`
	Authority               BugRegistrySnapshot `json:"authority"`
	References              []BugReference      `json:"references"`
	VerifiedReferences      int                 `json:"verified_references"`
	BrokenReferences        int                 `json:"broken_references"`
	UnverifiableReferences  int                 `json:"unverifiable_references"`
}

// CheckWorkspaceBugReferences validates the complete immutable workspace first,
// then checks only canonical integration/point bugs lists in every state and
// compiler/library scope. Independent tracker absence/invalidity never turns
// unknown references into broken or verified ones. Available unknown IDs are
// confirmed broken. Neither fixed/open status nor historical findings create
// dependencies or compiler-completion facts. The returned report is detached;
// its Verified flag is false for unavailable/invalid authority or bad refs.
// Contract: governance/governance-schema-v2.md §§2.2,4.1–4.2,7,9.
func CheckWorkspaceBugReferences(ctx context.Context, discovery *WorkspaceDiscovery, registry *BugRegistry) (BugReferenceReport, error) {
	if _, err := ValidateWorkspaceIntegrity(ctx, discovery); err != nil {
		return BugReferenceReport{}, err
	}
	authority := registry.Snapshot()
	report := BugReferenceReport{SchemaVersion: 1, GovernanceSchemaVersion: SchemaV2, Coverage: WorkspaceBugReferencesOnly, Authority: authority, Verified: authority.State == BugAuthorityAvailable, References: []BugReference{}}
	for _, source := range discovery.data.Fragments {
		if err := ctx.Err(); err != nil {
			return BugReferenceReport{}, err
		}
		document, err := ParseYAML(source.Registration.Path, source.Source)
		if err != nil {
			return BugReferenceReport{}, err
		}
		for i, node := range mappingNodeValue(document.Root, "integrations").Content {
			integration := mappingNodeValue(node, "id").Value
			base := fmt.Sprintf("integrations[%d]", i+1)
			collect := func(record *yaml.Node, field, pointID string) {
				list := mappingNodeValue(record, "bugs")
				if list == nil {
					return
				}
				for j, item := range list.Content {
					ref := BugReference{ID: BugID(item.Value), File: source.Registration.Path, Line: item.Line, Field: fmt.Sprintf("%s.bugs[%d]", field, j+1), IntegrationID: integration, PointID: pointID, Scope: source.Registration.ImplementationScope, State: BugReferenceUnverifiable}
					if authority.State == BugAuthorityAvailable {
						if registry.ids[ref.ID] {
							ref.State = BugReferenceVerified
							report.VerifiedReferences++
						} else {
							ref.State = BugReferenceBroken
							report.BrokenReferences++
							report.Verified = false
						}
					} else {
						report.UnverifiableReferences++
					}
					report.References = append(report.References, ref)
				}
			}
			collect(node, base, "")
			for _, state := range []string{"implemented", "partial", "remaining"} {
				for j, point := range mappingNodeValue(node, state).Content {
					collect(point, fmt.Sprintf("%s.%s[%d]", base, state, j+1), mappingNodeValue(point, "id").Value)
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return BugReferenceReport{}, err
	}
	return report, nil
}
