package governance

import "context"

// StageDecisionClosure reuses the shared paired mutation snapshot and staged
// transaction protocol. Complete records, identity and semantic preservation
// are validated before publication and against installed candidates.
// Contract: governance/governance-schema-v2.md §§7,9–10.
func (lease *WorkspaceLease) StageDecisionClosure(ctx context.Context, request DecisionClosureRequest) (*StagedWorkspace, DecisionClosurePreview, error) {
	before, originals, err := lease.decisionWriteSnapshot(ctx, ActiveDecisionsPath, ArchivedDecisionsPath)
	if err != nil {
		return nil, DecisionClosurePreview{}, err
	}
	preview, err := before.PreviewDecisionClosure(request)
	if err != nil {
		return nil, DecisionClosurePreview{}, err
	}
	if preview.AlreadyArchived {
		return nil, preview, nil
	}
	stage, err := lease.stageDecisionChanges(ctx, originals, preview.Changes, func(after *DecisionRegisters) error { return before.validateDecisionClosure(after, request.ID) })
	if err != nil {
		return nil, DecisionClosurePreview{}, err
	}
	return stage, cloneRecord(preview), nil
}
