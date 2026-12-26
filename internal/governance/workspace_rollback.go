package governance

import (
	"errors"
)

// rollback never runs after an attempted commit decision. It journals reverse
// actions, removes only verified new outputs, and restores original backup
// inodes. Any failure retains the lock and all remaining recovery material.
// Contract: governance/governance-schema-v2.md §10(5).
func (tx *workspaceTransaction) rollback() error {
	if tx.commitAttempted || tx.committed {
		return ErrRecoveryRequired
	}
	if err := tx.persist("rolling-back", ""); err != nil {
		return errors.Join(ErrRecoveryRequired, err)
	}
	for i := len(tx.journal.Files) - 1; i >= 0; i-- {
		file := tx.journal.Files[i]
		tx.journal.Files[i].State = "restoring"
		if err := tx.persist("restoring", file.Path); err != nil {
			return errors.Join(ErrRecoveryRequired, err)
		}
		if tx.installed[i] {
			if err := tx.requireFile(file.Path, tx.stage.created[file.Temporary]); err != nil {
				return err
			}
			if err := tx.removeFile("installed", file.Path); err != nil {
				return errors.Join(ErrRecoveryRequired, err)
			}
			tx.installed[i] = false
			if err := tx.syncParent("rollback", file.Path); err != nil {
				return errors.Join(ErrRecoveryRequired, err)
			}
		}
		if tx.backedUp[i] {
			if err := tx.requireFile(file.Backup, tx.stage.inputs[file.Path]); err != nil {
				return err
			}
			if err := tx.checkpoint("rename:restore", file.Path); err != nil {
				return errors.Join(ErrRecoveryRequired, err)
			}
			moved, err := renameWorkspaceFile(tx.stage.root, file.Backup, file.Path)
			if moved {
				tx.backedUp[i] = false
			}
			if err != nil {
				return errors.Join(ErrRecoveryRequired, err)
			}
		}
		if err := tx.requireFile(file.Path, tx.stage.inputs[file.Path]); err != nil {
			return err
		}
		if err := tx.syncParent("rollback", file.Path); err != nil {
			return errors.Join(ErrRecoveryRequired, err)
		}
		tx.journal.Files[i].State = "restored"
		if err := tx.persist("restored", file.Path); err != nil {
			return errors.Join(ErrRecoveryRequired, err)
		}
	}
	tx.rolledBack = true
	if err := tx.persist("rolled-back", ""); err != nil {
		return errors.Join(ErrRecoveryRequired, err)
	}
	// Uninstalled siblings still belong to this transaction; consumed siblings
	// must be absent, since their replacements have just been removed.
	for _, file := range tx.journal.Files {
		if file.Temporary == "" {
			continue
		}
		if err := absentWorkspaceFile(tx.stage.root, file.Temporary); err == nil {
			continue
		}
		if err := tx.requireFile(file.Temporary, tx.stage.created[file.Temporary]); err != nil {
			return err
		}
		if err := tx.removeFile("temporary", file.Temporary); err != nil {
			return errors.Join(ErrRecoveryRequired, err)
		}
	}
	for _, file := range tx.journal.Files {
		if err := tx.syncParent("rollback", file.Path); err != nil {
			return errors.Join(ErrRecoveryRequired, err)
		}
	}
	return tx.release()
}
