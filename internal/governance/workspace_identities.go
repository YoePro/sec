package governance

import (
	"context"
	"errors"
	"fmt"
)

const WorkspaceIdentitiesOnly Coverage = "workspace-identities-only"

var ErrIdentityCoverage = errors.New("complete registered v2 identity coverage is required")

// WorkspaceIdentityIndex certifies only local v2 records and global identity
// uniqueness within the immutable discovered snapshot. Allocation, registered
// ID origins/counter bounds, graph validity, decision/bug lookup and readiness
// have separate validation stages. Unseen checkout/branch history is not proved.
// Contract: governance/governance-schema-v2.md §§2.2,4.1–4.3,9; plan V2-04.
type WorkspaceIdentityIndex struct {
	index        *identityAccumulator
	dependencies []DependencyEdge // Collected facts; not validated by identity-only coverage.
}

func (index *WorkspaceIdentityIndex) Coverage() Coverage {
	if index == nil || index.index == nil {
		return ""
	}
	return WorkspaceIdentitiesOnly
}

func (index *WorkspaceIdentityIndex) Snapshot() IdentitySnapshot {
	return cloneRecord(index.index.data)
}

func (index *WorkspaceIdentityIndex) Integration(id string) (IdentityLocation, bool) {
	location, found := index.index.integrations[id]
	return location, found
}

func (index *WorkspaceIdentityIndex) Point(id PointID) (IdentityLocation, bool) {
	location, found := index.index.points[id]
	return location, found
}

// Legacy is an explicit legacy lookup, never an implicit canonical fallback.
func (index *WorkspaceIdentityIndex) Legacy(id string) (PointID, IdentityLocation, bool) {
	legacy, found := index.index.legacy[id]
	return legacy.PointID, legacy.Location, found
}

// ValidateWorkspaceIdentities reuses complete discovery sources and the closed
// local fragment reader. All registered scopes, including libraries, share the
// global namespaces. Mixed/standalone data cannot yield a partial global index.
// The function is pure over immutable source snapshots and performs no IO/write.
// Contract: governance/governance-schema-v2.md §§2.2,4.1–4.3,9.
func ValidateWorkspaceIdentities(ctx context.Context, discovery *WorkspaceDiscovery) (*WorkspaceIdentityIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if discovery == nil || discovery.data.Index.SchemaVersion != SchemaV2 || len(discovery.data.IndexSource) == 0 {
		return nil, fmt.Errorf("%w: standalone/local fragments or zero-value discovery cannot establish workspace uniqueness", ErrIdentityCoverage)
	}
	if discovery.data.MixedSchema {
		return nil, fmt.Errorf("%w: mixed-schema workspace has unmigrated sources; use its v1/local adapters without claiming global v2 identity validation", ErrIdentityCoverage)
	}
	index := newIdentityAccumulator()
	var dependencies []DependencyEdge
	contextIndex := &Index{data: discovery.data.Index}
	for _, source := range discovery.data.Fragments {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if source.Version != SchemaV2 {
			return nil, fmt.Errorf("%w: %s has schema version %d", ErrIdentityCoverage, source.Registration.Path, source.Version)
		}
		fragment, err := ParseV2Fragment(source.Registration.Path, source.Source, contextIndex)
		if err != nil {
			return nil, err
		}
		if err := index.add(fragment.identities); err != nil {
			return nil, err
		}
		dependencies = append(dependencies, fragment.identities.dependencies...)
	}
	if err := index.checkAliases(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &WorkspaceIdentityIndex{index: index, dependencies: dependencies}, nil
}
