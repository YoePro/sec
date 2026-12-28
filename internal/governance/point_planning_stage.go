package governance

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
)

func qualifyPlanningPreview(name string, preview PointPlanningPreview) PointPlanningPreview {
	for i := range preview.Changes {
		preview.Changes[i].Path = path.Join(name, preview.Changes[i].Path)
	}
	for i := range preview.Originals {
		preview.Originals[i].Path = path.Join(name, preview.Originals[i].Path)
	}
	for i := range preview.AffectedFiles {
		preview.AffectedFiles[i] = path.Join(name, preview.AffectedFiles[i])
	}
	return preview
}

// PreviewWorkspacePointPlanning renders a full immutable candidate under the
// existing compatible reader lease. Preview never changes counters or planning.
// Contract: governance/governance-schema-v2.md §§6.1,9–10.
func PreviewWorkspacePointPlanning(ctx context.Context, dir string, request PointPlanningRequest) (preview PointPlanningPreview, err error) {
	lease, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		return preview, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			preview = PointPlanningPreview{}
			err = errors.Join(err, closeErr)
		}
	}()
	before, err := readPointWorkspace(ctx, lease)
	if err != nil {
		return preview, err
	}
	preview, err = planPointPlanning(ctx, before, request)
	if err != nil {
		return PointPlanningPreview{}, err
	}
	return qualifyPlanningPreview(filepath.Base(filepath.Dir(lease.dir)), preview), nil
}

// StagePointPlanning recomputes the plan under the same writer used by shared
// point staging. A changed write set requires a new preview; multi-file moves
// and default pins commit or roll back as one existing journaled transaction.
// Contract: governance/governance-schema-v2.md §§6.1,9–10.
func (lease *WorkspaceLease) StagePointPlanning(ctx context.Context, request PointPlanningRequest) (*StagedWorkspace, PointPlanningPreview, error) {
	before, preview, err := lease.planPointPlanningWrite(ctx, request)
	if err != nil || preview.Unchanged {
		return nil, preview, err
	}
	stage, err := lease.stagePointWorkspace(ctx, before, preview.Changes, nil)
	if err != nil {
		return nil, PointPlanningPreview{}, err
	}
	return stage, cloneRecord(preview), nil
}
func (lease *WorkspaceLease) planPointPlanningWrite(ctx context.Context, request PointPlanningRequest) (*WorkspaceDiscovery, PointPlanningPreview, error) {
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.released || lease.owner == nil || lease.owner.Phase != "owned" || lease.staging != nil {
		return nil, PointPlanningPreview{}, fmt.Errorf("planning requires an unused exclusive writer lease")
	}
	if err := lease.checkOwner(); err != nil {
		return nil, PointPlanningPreview{}, err
	}
	before, err := readPointWorkspace(ctx, lease)
	if err != nil {
		return nil, PointPlanningPreview{}, err
	}
	preview, err := planPointPlanning(ctx, before, request)
	if err != nil {
		return nil, PointPlanningPreview{}, err
	}
	preview = qualifyPlanningPreview(filepath.Base(filepath.Dir(lease.dir)), preview)
	if !slices.Equal(lease.owner.AffectedFiles, preview.AffectedFiles) {
		return nil, PointPlanningPreview{}, fmt.Errorf("planning write set changed; obtain a fresh preview for %v", preview.AffectedFiles)
	}
	return before, preview, nil
}
