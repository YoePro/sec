package governance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
)

// publish persists a complete plan before mutation, then records each intent
// before moving originals to backups and installing replacements. It retains
// every original until installed-state validation and durable commit succeed.
// Contract: governance/governance-schema-v2.md §10(4)–(6).
func (tx *workspaceTransaction) publish(ctx context.Context) error {
	if err := tx.persist("publishing", ""); err != nil {
		return err
	}
	for i, file := range tx.journal.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		before := tx.stage.inputs[file.Path]
		current, err := snapshotFile(ctx, tx.stage.root, file.Path)
		if err != nil || !before.equal(current) {
			return errors.Join(ErrInputChanged, err)
		}
		if before.exists {
			if err := tx.checkpoint("sync:original", file.Path); err != nil {
				return err
			}
			original, err := tx.stage.root.Open(file.Path)
			if err != nil {
				return err
			}
			if err := errors.Join(original.Sync(), original.Close()); err != nil {
				return err
			}
			tx.journal.Files[i].State = "backing-up"
			if err := tx.persist("backing-up", file.Path); err != nil {
				return err
			}
			if err := tx.checkpoint("rename:backup", file.Path); err != nil {
				return err
			}
			moved, err := renameWorkspaceFile(tx.stage.root, file.Path, file.Backup)
			tx.backedUp[i] = moved
			if err != nil {
				return err
			}
			if err := tx.checkpoint("after:backup", file.Path); err != nil {
				return err
			}
			if err := tx.syncParent("publication", file.Path); err != nil {
				return err
			}
		}
		tx.journal.Files[i].State = "installing"
		if err := tx.persist("installing", file.Path); err != nil {
			return err
		}
		if !file.Delete {
			if err := tx.checkpoint("rename:install", file.Path); err != nil {
				return err
			}
			moved, err := renameWorkspaceFile(tx.stage.root, file.Temporary, file.Path)
			tx.installed[i] = moved
			if err != nil {
				return err
			}
			if err := tx.checkpoint("after:install", file.Path); err != nil {
				return err
			}
			if err := tx.syncParent("publication", file.Path); err != nil {
				return err
			}
		}
		tx.journal.Files[i].State = "installed"
		if err := tx.persist("installed", file.Path); err != nil {
			return err
		}
	}
	if err := tx.persist("validating-installed", ""); err != nil {
		return err
	}
	candidate, err := tx.installedCandidate(ctx)
	if err != nil {
		return err
	}
	if err := tx.checkpoint("validate:installed", ""); err != nil {
		return err
	}
	if err := tx.stage.validate(ctx, candidate); err != nil {
		return fmt.Errorf("installed workspace validation: %w", err)
	}
	if _, err := tx.installedCandidate(ctx); err != nil {
		return err
	}
	tx.journal.Committed = true
	tx.commitAttempted = true
	if err := tx.persist("committed", ""); err != nil {
		return err
	}
	tx.committed = true
	return tx.checkpoint("after:commit", "")
}

func (tx *workspaceTransaction) installedCandidate(ctx context.Context) (CandidateWorkspace, error) {
	candidate := CandidateWorkspace{files: make(map[string][]byte, len(tx.stage.inputs))}
	expected := make(map[string]fileSnapshot, len(tx.stage.inputs))
	for name, original := range tx.stage.inputs {
		expected[name] = original
	}
	for _, file := range tx.journal.Files {
		if file.Delete {
			expected[file.Path] = fileSnapshot{}
		} else {
			expected[file.Path] = tx.stage.created[file.Temporary]
		}
		if file.Original.Exists {
			backup, err := snapshotFile(ctx, tx.stage.root, file.Backup)
			if err != nil || !tx.stage.inputs[file.Path].equal(backup) {
				return CandidateWorkspace{}, errors.Join(ErrRecoveryRequired, fmt.Errorf("original backup changed: %s: %v", file.Path, err))
			}
		}
	}
	for _, input := range tx.stage.manifest.Inputs {
		current, err := snapshotFile(ctx, tx.stage.root, input.Path)
		if err != nil || !expected[input.Path].equal(current) {
			return CandidateWorkspace{}, errors.Join(ErrInputChanged, stageError(input.Path, err))
		}
		if current.exists {
			candidate.files[input.Path] = current.data
		}
	}
	return candidate, ctx.Err()
}

func (tx *workspaceTransaction) syncParent(operation, file string) error {
	if err := tx.checkpoint("sync:"+operation, file); err != nil {
		return err
	}
	return tx.stage.syncDir(tx.stage.root, path.Dir(file))
}

func (tx *workspaceTransaction) requireFile(name string, expected fileSnapshot) error {
	current, err := snapshotFile(context.Background(), tx.stage.root, name)
	if err != nil || !expected.equal(current) {
		return errors.Join(ErrRecoveryRequired, fmt.Errorf("refuse changed transaction file %s: %v", name, err))
	}
	return nil
}

func (tx *workspaceTransaction) removeFile(point, name string) error {
	if err := tx.checkpoint("remove:"+point, name); err != nil {
		return err
	}
	return tx.stage.root.Remove(name)
}

func absentWorkspaceFile(root *os.Root, name string) error {
	if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("transaction destination must be absent: %s: %v", name, err)
	}
	return nil
}
