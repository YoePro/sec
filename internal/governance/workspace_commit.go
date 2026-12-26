package governance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// cleanup is exclusively postcommit. Failures are cleanup-pending, never a
// reason to restore old data. Successfully removed backups are remembered, and
// their parent directories are synced again on retry before ownership release.
// Contract: governance/governance-schema-v2.md §10(6).
func (tx *workspaceTransaction) cleanup() (PublicationResult, error) {
	result := PublicationResult{Committed: true}
	if tx.done {
		return result, nil
	}
	if err := tx.cleanupCommitted(); err != nil {
		result.CleanupPending, result.RecoveryRequired = true, true
		return result, errors.Join(ErrCleanupPending, err)
	}
	return result, nil
}

func (tx *workspaceTransaction) cleanupCommitted() error {
	if !tx.committed {
		return fmt.Errorf("cleanup requires durable commit")
	}
	if tx.cleanupComplete {
		return tx.release()
	}
	if err := tx.persist("cleaning-committed", ""); err != nil {
		return err
	}
	for i, file := range tx.journal.Files {
		if file.Temporary != "" {
			if err := absentWorkspaceFile(tx.stage.root, file.Temporary); err != nil {
				return err
			}
		}
		expected := fileSnapshot{}
		if !file.Delete {
			expected = tx.stage.created[file.Temporary]
		}
		if err := tx.requireFile(file.Path, expected); err != nil {
			return err
		}
		if !file.Original.Exists {
			continue
		}
		if tx.backupRemoved[i] {
			if err := absentWorkspaceFile(tx.stage.root, file.Backup); err != nil {
				return err
			}
		} else {
			if err := tx.requireFile(file.Backup, tx.stage.inputs[file.Path]); err != nil {
				return err
			}
			if !tx.journal.KeepBackups {
				tx.journal.Files[i].State = "removing-backup"
				if err := tx.persist("cleaning-committed", file.Path); err != nil {
					return err
				}
				if err := tx.removeFile("backup", file.Backup); err != nil {
					return err
				}
				tx.backupRemoved[i] = true
				if err := tx.checkpoint("after:remove-backup", file.Backup); err != nil {
					return err
				}
			}
		}
		if err := tx.syncParent("cleanup", file.Path); err != nil {
			return err
		}
		tx.journal.Files[i].State = "cleaned"
		if err := tx.persist("cleaning-committed", file.Path); err != nil {
			return err
		}
	}
	if err := tx.persist("cleanup-complete", ""); err != nil {
		return err
	}
	tx.cleanupComplete = true
	return tx.release()
}

// release drops operational ownership only after the workspace is durably
// committed/cleaned or rolled back. Unlink/sync/unlock progress is remembered so
// postcommit retries never require rollback or accidentally adopt a new owner.
// Contract: governance/governance-schema-v2.md §10(5)–(6).
func (tx *workspaceTransaction) release() error {
	lease := tx.stage.lease
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if tx.done {
		return nil
	}
	if !tx.ownerUnlinked {
		if err := lease.checkOwner(); err != nil {
			return err
		}
		if err := tx.checkpoint("release:owner", ""); err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(lease.dir, "owner.json")); err != nil {
			return err
		}
		tx.ownerUnlinked = true
	}
	if !tx.ownerSynced {
		if _, err := os.Lstat(filepath.Join(lease.dir, "owner.json")); !errors.Is(err, os.ErrNotExist) {
			return errors.Join(ErrRecoveryRequired, fmt.Errorf("ownership reappeared during release: %v", err))
		}
		if err := tx.checkpoint("sync:lock-release", ""); err != nil {
			return err
		}
		if err := syncLockDirectory(lease.dir); err != nil {
			return err
		}
		tx.ownerSynced = true
		lease.owner = nil
	}
	if !tx.rootClosed {
		if err := tx.checkpoint("release:root", ""); err != nil {
			return err
		}
		err := tx.stage.root.Close()
		tx.rootClosed = true
		if err != nil {
			return err
		}
	}
	if err := tx.checkpoint("release:guard", ""); err != nil {
		return err
	}
	if err := lease.guard.Close(); err != nil {
		return err
	}
	lease.released, lease.staging, tx.stage.aborted, tx.done = true, nil, true, true
	return nil
}
