package governance

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
)

// PreviewWorkspaceLegacyEdit uses the same complete discovery and reader lock
// as explicit v2 commands. It never issues IDs or writes ledger data.
// Contract: governance/governance-schema-v2.md §§9–10.
func PreviewWorkspaceLegacyEdit(ctx context.Context, dir string, request LegacyEditRequest) (preview LegacyEditPreview, err error) {
	lease, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		return preview, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			preview = LegacyEditPreview{}
			err = errors.Join(err, closeErr)
		}
	}()
	before, err := readPointWorkspace(ctx, lease)
	if err != nil {
		return preview, err
	}
	return planLegacyEdit(ctx, filepath.Dir(lease.dir), before, request)
}

// StageLegacyEdit recomputes adapters under the existing exclusive writer and
// stages the exact validated candidate through the shared journal/rollback path.
// Contract: governance/governance-schema-v2.md §§9–10.
func (lease *WorkspaceLease) StageLegacyEdit(ctx context.Context, request LegacyEditRequest) (*StagedWorkspace, LegacyEditPreview, error) {
	before, preview, err := lease.planLegacyWrite(ctx, request)
	if err != nil || len(preview.Changes) == 0 {
		return nil, preview, err
	}
	stage, err := lease.stagePointWorkspace(ctx, before, preview.Changes, nil)
	if err != nil {
		return nil, LegacyEditPreview{}, err
	}
	return stage, cloneRecord(preview), nil
}
func (lease *WorkspaceLease) planLegacyWrite(ctx context.Context, request LegacyEditRequest) (*WorkspaceDiscovery, LegacyEditPreview, error) {
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.released || lease.owner == nil || lease.owner.Phase != "owned" || lease.staging != nil {
		return nil, LegacyEditPreview{}, fmt.Errorf("legacy adapter requires an unused exclusive writer lease")
	}
	if err := lease.checkOwner(); err != nil {
		return nil, LegacyEditPreview{}, err
	}
	before, err := readPointWorkspace(ctx, lease)
	if err != nil {
		return nil, LegacyEditPreview{}, err
	}
	preview, err := planLegacyEdit(ctx, filepath.Dir(lease.dir), before, request)
	if err != nil {
		return nil, LegacyEditPreview{}, err
	}
	if !slices.Equal(lease.owner.AffectedFiles, preview.AffectedFiles) {
		return nil, LegacyEditPreview{}, fmt.Errorf("legacy edit write set changed; obtain a fresh preview for %v", preview.AffectedFiles)
	}
	return before, preview, nil
}
func sortLegacyPreview(preview *LegacyEditPreview) {
	sort.Strings(preview.AffectedFiles)
	sort.Slice(preview.Changes, func(i, j int) bool { return preview.Changes[i].Path < preview.Changes[j].Path })
	sort.Slice(preview.Originals, func(i, j int) bool { return preview.Originals[i].Path < preview.Originals[j].Path })
}
