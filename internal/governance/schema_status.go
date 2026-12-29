package governance

import (
	"context"
	"fmt"
)

// CheckExplicitV2Workspace composes permanent discovery/global validation and
// additionally requires every fragment's explicit schema declaration. It keeps
// post-cutover status strict without retaining conversion policy, migration
// defaults, persistence or a fallback to standalone/legacy readers.
// Contract: governance/governance-schema-v2.md §§2.2,9,12; plan V2-11.
func CheckExplicitV2Workspace(ctx context.Context, dir string) (*WorkspaceIntegrity, error) {
	discovery, err := DiscoverV2Workspace(ctx, dir)
	if err != nil {
		return nil, err
	}
	integrity, err := ValidateWorkspaceIntegrity(ctx, discovery)
	if err != nil {
		return nil, err
	}
	for _, fragment := range discovery.data.Fragments {
		if fragment.Version != SchemaV2 || fragment.SchemaInherited {
			return nil, fmt.Errorf("complete post-cutover status requires explicit schema_version 2: %s", fragment.Registration.Path)
		}
	}
	return integrity, nil
}
