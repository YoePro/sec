package governance

import "context"

const WorkspaceIntegrityOnly Coverage = "workspace-integrity-only"

// WorkspaceIntegrity certifies exactly V2-04's present-snapshot invariants:
// complete v2 registration/discovery, local records, global identity/alias
// uniqueness, registered origins/counter bounds and hard dependency integrity.
// It is not a full-v2 migration, external-register, readiness, scheduling,
// version-query or unseen-history certificate. No persistent state is added.
// Contract: governance/governance-schema-v2.md §§2.2,3–4,6.3,9; plan V2-04.
type WorkspaceIntegrity struct {
	index        IndexSnapshot
	origins      *WorkspaceOriginIndex
	dependencies *WorkspaceDependencyGraph
}

type WorkspaceIntegritySnapshot struct {
	Index        IndexSnapshot
	Identities   IdentitySnapshot
	Origins      OriginSnapshot
	Dependencies DependencySnapshot
}

func (workspace *WorkspaceIntegrity) Coverage() Coverage {
	if workspace == nil || workspace.origins == nil || workspace.dependencies == nil {
		return ""
	}
	return WorkspaceIntegrityOnly
}

// Snapshot returns detached views from the existing typed validation stages.
func (workspace *WorkspaceIntegrity) Snapshot() WorkspaceIntegritySnapshot {
	return WorkspaceIntegritySnapshot{Index: cloneRecord(workspace.index), Identities: workspace.origins.identities.Snapshot(), Origins: workspace.origins.Snapshot(), Dependencies: workspace.dependencies.Snapshot()}
}

// ValidateWorkspaceIntegrity composes existing validators over one immutable
// complete discovery and one shared identity index. No error yields a partial
// certificate; mixed/standalone contexts retain ErrIdentityCoverage. Narrower
// APIs keep their original, explicitly limited coverage and never become a
// fallback after this operation fails.
// Contract: governance/governance-schema-v2.md §§2.2,3–4,6.3,9.
func ValidateWorkspaceIntegrity(ctx context.Context, discovery *WorkspaceDiscovery) (*WorkspaceIntegrity, error) {
	identities, err := ValidateWorkspaceIdentities(ctx, discovery)
	if err != nil {
		return nil, err
	}
	origins, err := validateWorkspaceOrigins(ctx, discovery, identities)
	if err != nil {
		return nil, err
	}
	dependencies, err := validateWorkspaceDependencies(ctx, identities)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &WorkspaceIntegrity{index: cloneRecord(discovery.data.Index), origins: origins, dependencies: dependencies}, nil
}

// CheckV2Workspace discovers through the shared read-lease protocol and validates
// its immutable snapshot. Missing/malformed/v1/unsupported indexes are errors,
// never permission for an implicit standalone or partially validated success.
// Existing v1 CLI read paths remain separate explicit adapters.
// Contract: governance/governance-schema-v2.md §§2.2,3.1,9–10.
func CheckV2Workspace(ctx context.Context, ledgerDir string) (*WorkspaceIntegrity, error) {
	discovery, err := DiscoverV2Workspace(ctx, ledgerDir)
	if err != nil {
		return nil, err
	}
	return ValidateWorkspaceIntegrity(ctx, discovery)
}
