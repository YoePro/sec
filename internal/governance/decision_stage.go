package governance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
)

// decisionWriteSnapshot supplies one exclusive paired snapshot to all record
// mutation plans. Lease lifecycle and the exact operation write set are checked centrally.
// Contract: governance/governance-schema-v2.md §§7,9–10.
func (lease *WorkspaceLease) decisionWriteSnapshot(ctx context.Context, affected ...string) (*DecisionRegisters, map[string]fileSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.released || lease.owner == nil || lease.owner.Phase != "owned" || lease.staging != nil {
		return nil, nil, fmt.Errorf("decision mutation requires an unused exclusive writer lease")
	}
	if err := lease.checkOwner(); err != nil {
		return nil, nil, err
	}
	if len(lease.owner.AffectedFiles) != len(affected) {
		return nil, nil, fmt.Errorf("decision mutation affected files do not match its write set")
	}
	for _, name := range affected {
		if !slices.Contains(lease.owner.AffectedFiles, name) {
			return nil, nil, fmt.Errorf("decision mutation affected files do not match its write set")
		}
	}
	root, err := os.OpenRoot(filepath.Dir(filepath.Dir(lease.dir)))
	if err != nil {
		return nil, nil, err
	}
	registers, snapshots, readErr := readDecisionRegisters(ctx, root)
	if err := errors.Join(readErr, root.Close()); err != nil {
		return nil, nil, err
	}
	return registers, snapshots, nil
}

// stageDecisionChanges is shared by add/edit and closure. Absent archive inputs
// stay guarded even when not created; complete candidate/schema/delta checks and
// original fingerprints run before staging and installed publication validation.
// Contract: governance/governance-schema-v2.md §§7,9–10.
func (lease *WorkspaceLease) stageDecisionChanges(ctx context.Context, originals map[string]fileSnapshot, changes []WorkspaceChange, validateDelta func(*DecisionRegisters) error) (*StagedWorkspace, error) {
	inputs := []string{ArchivedDecisionsPath, ActiveDecisionsPath}
	expected := map[string][]byte{}
	for name, source := range originals {
		if source.exists {
			expected[name] = bytes.Clone(source.data)
		}
	}
	for _, change := range changes {
		expected[change.Path] = bytes.Clone(change.Data)
	}
	names := []string{}
	for name := range expected {
		names = append(names, name)
	}
	sort.Strings(names)
	validate := func(ctx context.Context, candidate CandidateWorkspace) error {
		if !reflect.DeepEqual(candidate.Files(), names) {
			return fmt.Errorf("decision candidate inventory changed")
		}
		for _, name := range names {
			actual, err := candidate.ReadFile(name)
			if err != nil {
				return err
			}
			if !bytes.Equal(actual, expected[name]) {
				return fmt.Errorf("%w: decision candidate %s", ErrInputChanged, name)
			}
		}
		active, _ := candidate.ReadFile(ActiveDecisionsPath)
		_, archivePresent := expected[ArchivedDecisionsPath]
		var archive []byte
		if archivePresent {
			archive, _ = candidate.ReadFile(ArchivedDecisionsPath)
		}
		after, err := parseDecisionRegisters(active, archive, archivePresent)
		if err != nil {
			return err
		}
		if err := validateDelta(after); err != nil {
			return err
		}
		return ctx.Err()
	}
	stage, err := lease.beginStaging(ctx, inputs, changes, validate)
	if err != nil {
		return nil, err
	}
	for _, name := range inputs {
		if !originals[name].equal(stage.inputs[name]) {
			err = fmt.Errorf("%w: decision register %s", ErrInputChanged, name)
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
