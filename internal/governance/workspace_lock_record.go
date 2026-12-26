package governance

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// checkLockArtifacts is deliberately conservative: an owner record or a torn
// temporary record after process death is not proof of an untouched workspace.
// Never erase unknown recovery artifacts or attempt PID-only stale-lock repair.
// Contract: governance/governance-schema-v2.md §10, interrupted lock updates.
func checkLockArtifacts(dir string, owned bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == "guard" || (owned && entry.Name() == "owner.json") {
			continue
		}
		return fmt.Errorf("%w: inspect yamlstatus.lock/%s", ErrRecoveryRequired, entry.Name())
	}
	return nil
}

// publishOwner uses a new sibling, fsync, atomic rename and directory fsync.
// No handle is returned until the record is durable. Interrupted/failed writes
// leave their artifacts for explicit recovery and never authorize data edits.
// Contract: governance/governance-schema-v2.md §10, lock update protocol.
func (lease *WorkspaceLease) publishOwner() error {
	lease.owner.OwnerToken = rand.Text()
	lease.owner.Started = time.Now().UTC().Format(time.RFC3339Nano)
	return lease.writeOwner(*lease.owner)
}

// writeOwner atomically updates only operational ownership/recovery facts.
// The caller holds lease.mu once the lease is visible to other goroutines.
// Contract: governance/governance-schema-v2.md §10, interrupted lock updates.
func (lease *WorkspaceLease) writeOwner(owner WorkspaceOwner) error {
	raw, err := json.Marshal(owner)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tempPath := filepath.Join(lease.dir, "owner-"+rand.Text()+".tmp")
	if err := lease.recordCheckpoint("file-create", tempPath); err != nil {
		return err
	}
	file, err := os.OpenFile(tempPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	writeErr := lease.recordCheckpoint("file-write", tempPath)
	if writeErr == nil {
		_, writeErr = file.Write(raw)
	}
	if writeErr == nil {
		writeErr = lease.recordCheckpoint("file-sync", tempPath)
		if writeErr == nil {
			writeErr = file.Sync()
		}
	}
	closeErr := lease.recordCheckpoint("file-close", tempPath)
	if err := errors.Join(writeErr, closeErr, file.Close()); err != nil {
		return err
	}
	if err := lease.recordCheckpoint("file-rename", tempPath); err != nil {
		return err
	}
	if err := os.Rename(tempPath, filepath.Join(lease.dir, "owner.json")); err != nil {
		return err
	}
	if err := lease.recordCheckpoint("directory-sync", lease.dir); err != nil {
		return err
	}
	if err := syncLockDirectory(lease.dir); err != nil {
		return err
	}
	lease.owner, lease.ownerRaw = &owner, raw
	return nil
}

func (lease *WorkspaceLease) recordCheckpoint(point, file string) error {
	if lease.recordFault != nil {
		return lease.recordFault(point, file)
	}
	return nil
}

func (lease *WorkspaceLease) checkOwner() error {
	if err := checkLockArtifacts(lease.dir, true); err != nil {
		return err
	}
	ownerPath := filepath.Join(lease.dir, "owner.json")
	raw, err := os.ReadFile(ownerPath)
	if err != nil || !bytes.Equal(raw, lease.ownerRaw) {
		return fmt.Errorf("%w: ownership record changed or is unreadable: %v", ErrRecoveryRequired, err)
	}
	return nil
}

func (lease *WorkspaceLease) removeOwner() error {
	if err := lease.checkOwner(); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(lease.dir, "owner.json")); err != nil {
		return err
	}
	// Keep ownership in memory until the unlink is durable. If this sync fails,
	// the lease is not released and subsequent Close must fail closed; explicit
	// recovery will inspect the actual filesystem, never silently unlock it.
	return syncLockDirectory(lease.dir)
}

func syncLockDirectory(dir string) error {
	file, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}
