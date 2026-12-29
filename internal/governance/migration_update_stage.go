package governance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
)

// stageMigrationPlan binds the approved converter output to exact candidate and
// installed bytes. All source/authority inputs, physical inventory and closed
// global integrity are checked using the same staging/publication engine as
// ordinary mutations. Its validator runs again on actual installed documents.
// Contract: governance/governance-schema-v2.md §§10–12.
func (lease *WorkspaceLease) stageMigrationPlan(ctx context.Context, plan *migrationUpdatePlan) (*StagedWorkspace, error) {
	expected := map[string][]byte{}
	for name, source := range plan.inputs {
		if source.exists {
			expected[name] = bytes.Clone(source.data)
		}
	}
	for _, change := range plan.preview.Changes {
		expected[change.Path] = bytes.Clone(change.Data)
	}
	names := make([]string, 0, len(expected))
	for name := range expected {
		names = append(names, name)
	}
	sort.Strings(names)
	validate := func(ctx context.Context, candidate CandidateWorkspace) error {
		if !reflect.DeepEqual(candidate.Files(), names) {
			return fmt.Errorf("migration candidate inventory changed")
		}
		for _, name := range names {
			source, err := candidate.ReadFile(name)
			if err != nil {
				return err
			}
			if !bytes.Equal(source, expected[name]) {
				return fmt.Errorf("%w: migration candidate %s", ErrInputChanged, name)
			}
		}
		changes := cloneRecord(plan.preview.Changes)
		for i := range changes {
			changes[i].Data, _ = candidate.ReadFile(changes[i].Path)
		}
		after, err := migrationUpdateCandidate(plan.ledgerName, changes)
		if err != nil {
			return err
		}
		if _, err := ValidateWorkspaceIntegrity(ctx, after); err != nil {
			return err
		}
		return checkWorkspaceInventory(ctx, plan.ledgerDir, plan.ledgerName, expected, after)
	}
	stage, err := lease.beginStaging(ctx, migrationUpdateInputNames(plan.inputs), plan.preview.Changes, validate)
	if err != nil {
		return nil, err
	}
	for name, before := range plan.inputs {
		if !before.equal(stage.inputs[name]) {
			err = fmt.Errorf("%w: migration snapshot %s", ErrInputChanged, name)
			break
		}
	}
	if err == nil {
		err = stage.prepare(ctx)
	}
	if err != nil {
		return nil, errors.Join(err, stage.Abort())
	}
	return stage, nil
}
