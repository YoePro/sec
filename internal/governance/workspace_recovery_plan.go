package governance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
)

// planWorkspaceRecovery reconciles durable receipts with every physical input,
// original, backup and temporary before authorizing any action. Inode identity
// distinguishes no-op replacements with identical bytes; ambiguity fails closed.
// Contract: governance/governance-schema-v2.md §10, interrupted recovery.
func planWorkspaceRecovery(ctx context.Context, lease *WorkspaceLease) (*StagedWorkspace, string, error) {
	owner := lease.owner
	if owner.Preparation == nil {
		return nil, "release", nil
	}
	root, err := os.OpenRoot(filepath.Dir(filepath.Dir(lease.dir)))
	if err != nil {
		return nil, "", err
	}
	stage := &StagedWorkspace{lease: lease, root: root, manifest: cloneRecord(*owner.Preparation), inputs: map[string]fileSnapshot{}, created: map[string]fileSnapshot{}, syncDir: syncRootDirectory}
	if err := stage.reconstruct(ctx, owner); err != nil {
		_ = root.Close()
		return nil, "", err
	}
	if stage.tx != nil {
		if stage.tx.committed {
			return stage, "finish-cleanup", nil
		}
		return stage, "rollback", nil
	}
	return stage, "abort-staging", nil
}

func fingerprintMatches(record StagingInput, actual fileSnapshot) bool {
	return reflect.DeepEqual(record, snapshotRecord(record.Path, actual))
}

func (stage *StagedWorkspace) reconstruct(ctx context.Context, owner *WorkspaceOwner) error {
	changed := map[string]bool{}
	for _, file := range stage.manifest.Files {
		changed[file.Path] = true
	}
	for _, input := range stage.manifest.Inputs {
		if changed[input.Path] && owner.Transaction != nil {
			continue
		}
		actual, err := snapshotFile(ctx, stage.root, input.Path)
		if err != nil || !fingerprintMatches(input, actual) {
			return fmt.Errorf("input no longer matches recovery snapshot: %s: %v", input.Path, err)
		}
		stage.inputs[input.Path] = actual
	}
	if owner.Transaction == nil {
		for _, file := range stage.manifest.Files {
			if err := absentWorkspaceFile(stage.root, file.Backup); err != nil {
				return err
			}
			if file.Temporary == "" {
				continue
			}
			actual, err := snapshotFile(ctx, stage.root, file.Temporary)
			if err != nil {
				return err
			}
			if actual.exists {
				if file.Prepared == nil || !fingerprintMatches(*file.Prepared, actual) {
					return fmt.Errorf("temporary has no verified ownership receipt: %s", file.Temporary)
				}
				stage.created[file.Temporary] = actual
			}
		}
		return nil
	}
	n := len(owner.Transaction.Files)
	tx := &workspaceTransaction{stage: stage, journal: cloneRecord(*owner.Transaction), committed: owner.Transaction.Committed,
		commitAttempted: owner.Transaction.Committed, backedUp: make([]bool, n), installed: make([]bool, n), backupRemoved: make([]bool, n)}
	stage.tx = tx
	for i, file := range tx.journal.Files {
		original, err := snapshotFile(ctx, stage.root, file.Path)
		if err != nil {
			return err
		}
		backup, err := snapshotFile(ctx, stage.root, file.Backup)
		if err != nil {
			return err
		}
		var temporary fileSnapshot
		if !file.Delete {
			temporary, err = snapshotFile(ctx, stage.root, file.Temporary)
			if err != nil {
				return err
			}
		}
		if tx.committed {
			if err := tx.reconstructCommitted(i, original, backup, temporary); err != nil {
				return err
			}
		} else if err := tx.reconstructUncommitted(i, original, backup, temporary); err != nil {
			return err
		}
	}
	return nil
}

func (tx *workspaceTransaction) reconstructCommitted(i int, original, backup, temporary fileSnapshot) error {
	file := tx.journal.Files[i]
	if temporary.exists || (file.Delete && original.exists) || (!file.Delete && !fingerprintMatches(*file.Replacement, original)) {
		return fmt.Errorf("committed output changed: %s", file.Path)
	}
	if !file.Delete {
		tx.stage.created[file.Temporary] = original
	}
	if backup.exists {
		if !file.Original.Exists || !fingerprintMatches(file.Original, backup) {
			return fmt.Errorf("foreign or changed backup: %s", file.Backup)
		}
		tx.stage.inputs[file.Path] = backup
	} else if file.Original.Exists {
		if tx.journal.KeepBackups || !slices.Contains([]string{"removing-backup", "cleaned"}, file.State) {
			return fmt.Errorf("original backup absent without cleanup intent: %s", file.Backup)
		}
		tx.backupRemoved[i] = true
	}
	return nil
}

func (tx *workspaceTransaction) reconstructUncommitted(i int, original, backup, temporary fileSnapshot) error {
	file := tx.journal.Files[i]
	originalIsOld := file.Original.Exists && fingerprintMatches(file.Original, original)
	originalIsNew := !file.Delete && fingerprintMatches(*file.Replacement, original)
	if backup.exists && (!file.Original.Exists || !fingerprintMatches(file.Original, backup)) {
		return fmt.Errorf("foreign or changed backup: %s", file.Backup)
	}
	if file.Original.Exists {
		if backup.exists {
			if original.exists && !originalIsNew {
				return fmt.Errorf("ambiguous original beside backup: %s", file.Path)
			}
			tx.stage.inputs[file.Path], tx.backedUp[i] = backup, true
		} else if originalIsOld {
			tx.stage.inputs[file.Path] = original
		} else {
			return fmt.Errorf("recoverable original missing: %s", file.Path)
		}
	} else {
		if original.exists && !originalIsNew {
			return fmt.Errorf("foreign new-file destination: %s", file.Path)
		}
		tx.stage.inputs[file.Path] = fileSnapshot{}
	}
	if originalIsNew {
		tx.installed[i] = true
		tx.stage.created[file.Temporary] = original
	}
	if temporary.exists {
		if file.Delete || originalIsNew || !fingerprintMatches(*file.Replacement, temporary) {
			return fmt.Errorf("foreign or ambiguous temporary: %s", file.Temporary)
		}
		tx.stage.created[file.Temporary] = temporary
	}
	return nil
}
