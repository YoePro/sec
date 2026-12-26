package governance

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sync"
)

// StagedWorkspace owns temporary siblings under an exclusive writer lease.
// Publish runs the separate journal/install/commit protocol. Before publication,
// Abort must finish successfully before ordinary lease release; interrupted
// preparations or publications require recovery.
// Contract: governance/governance-schema-v2.md §10(1)–(3).
type StagedWorkspace struct {
	mu       sync.Mutex
	lease    *WorkspaceLease
	root     *os.Root
	inputs   map[string]fileSnapshot
	changes  []WorkspaceChange
	manifest StagingManifest
	created  map[string]fileSnapshot
	validate CandidateValidator
	syncDir  func(*os.Root, string) error
	aborted  bool
	tx       *workspaceTransaction
	fault    func(point, file string) error
	ioFault  func(point, file string) error
}

// StageWorkspace snapshots the complete caller-declared source inventory and
// writes all replacements to new sibling files. The validator sees unchanged
// inputs plus actual closed temporary output, including creations/deletions.
// Every changed path must occur in inputs and in this lease's affected files.
// The repository root is the parent of the locked ledger directory.
// Failed preparation cleans only its owned temporaries; cleanup failure leaves
// the lease blocked with recovery evidence. No original is ever renamed here.
// Contract: governance/governance-schema-v2.md §10(1)–(3).
func (lease *WorkspaceLease) StageWorkspace(ctx context.Context, inputs []string, changes []WorkspaceChange, validate CandidateValidator) (*StagedWorkspace, error) {
	stage, err := lease.beginStaging(ctx, inputs, changes, validate)
	if err != nil {
		return nil, err
	}
	if err := stage.prepare(ctx); err != nil {
		return nil, errors.Join(err, stage.Abort())
	}
	return stage, nil
}

func (lease *WorkspaceLease) beginStaging(ctx context.Context, inputs []string, changes []WorkspaceChange, validate CandidateValidator) (*StagedWorkspace, error) {
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.released || lease.owner == nil || lease.owner.Phase != "owned" || lease.staging != nil {
		return nil, fmt.Errorf("staging requires an unused exclusive writer lease")
	}
	if err := lease.checkOwner(); err != nil {
		return nil, err
	}
	if validate == nil || len(changes) == 0 {
		return nil, fmt.Errorf("staging requires changes and a complete candidate validator")
	}
	root, err := os.OpenRoot(filepath.Dir(filepath.Dir(lease.dir)))
	if err != nil {
		return nil, err
	}
	stage := &StagedWorkspace{lease: lease, root: root, validate: validate, syncDir: syncRootDirectory, created: map[string]fileSnapshot{}}
	if err := stage.plan(ctx, inputs, changes, rand.Text()); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	lease.staging = stage
	next := cloneRecord(*lease.owner)
	manifest := cloneRecord(stage.manifest)
	next.Phase, next.Preparation = "staging", &manifest
	if err := lease.writeOwner(next); err != nil {
		// Do not pretend an interrupted metadata update was never published.
		_ = root.Close()
		return nil, errors.Join(ErrRecoveryRequired, err)
	}
	return stage, nil
}

func (stage *StagedWorkspace) prepare(ctx context.Context) error {
	for i, change := range stage.changes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if change.Delete {
			continue
		}
		if err := stage.setPhase("staging", change.Path); err != nil {
			return err
		}
		if err := stage.writeSibling(i); err != nil {
			return stageError(change.Path, err)
		}
		record := snapshotRecord(stage.manifest.Files[i].Temporary, stage.created[stage.manifest.Files[i].Temporary])
		stage.manifest.Files[i].Prepared = &record
		if err := stage.setPhase("staging", change.Path); err != nil {
			return err
		}
	}
	return stage.Validate(ctx)
}

func (stage *StagedWorkspace) setPhase(phase, current string) error {
	stage.lease.mu.Lock()
	defer stage.lease.mu.Unlock()
	if err := stage.lease.checkOwner(); err != nil {
		return err
	}
	next := cloneRecord(*stage.lease.owner)
	next.Phase, next.CurrentPath = phase, current
	manifest := cloneRecord(stage.manifest)
	next.Preparation = &manifest
	if err := stage.lease.writeOwner(next); err != nil {
		return errors.Join(ErrRecoveryRequired, err)
	}
	return nil
}

func (stage *StagedWorkspace) Manifest() StagingManifest {
	stage.mu.Lock()
	defer stage.mu.Unlock()
	return cloneRecord(stage.manifest)
}

// Validate rechecks originals and staged bytes around whole-candidate validation.
// Its success is not a permanent publication permission: a future transaction
// must recheck immediately before the first original-to-backup rename.
// Contract: governance/governance-schema-v2.md §10(3).
func (stage *StagedWorkspace) Validate(ctx context.Context) error {
	stage.mu.Lock()
	defer stage.mu.Unlock()
	if stage.aborted || stage.tx != nil {
		return fmt.Errorf("staging has been aborted")
	}
	candidate, err := stage.checkUnchanged(ctx)
	if err != nil {
		return err
	}
	if err := stage.validate(ctx, candidate); err != nil {
		return fmt.Errorf("candidate validation: %w", err)
	}
	if _, err := stage.checkUnchanged(ctx); err != nil {
		return err
	}
	return stage.setPhase("prepared", "")
}

// CheckUnchanged checks all validation inputs, backup destinations and staged
// bytes again; it neither installs anything nor replaces semantic validation.
func (stage *StagedWorkspace) CheckUnchanged(ctx context.Context) error {
	stage.mu.Lock()
	defer stage.mu.Unlock()
	if stage.aborted || stage.tx != nil {
		return fmt.Errorf("staging has been aborted")
	}
	_, err := stage.checkUnchanged(ctx)
	return err
}

// Abort removes only this preparation's identifiable temporary siblings, syncs
// their directories, and clears its durable manifest before enabling release.
// A foreign replacement/changed output or any cleanup failure preserves the
// lock and recovery record. Original data is never restored or altered here.
// Contract: governance/governance-schema-v2.md §10(2)–(3), prepublication abort.
func (stage *StagedWorkspace) Abort() error {
	stage.mu.Lock()
	defer stage.mu.Unlock()
	if stage.aborted {
		return nil
	}
	if stage.tx != nil {
		return fmt.Errorf("publication started; use transaction cleanup/recovery, not staging abort")
	}
	stage.lease.mu.Lock()
	defer stage.lease.mu.Unlock()
	if err := stage.lease.checkOwner(); err != nil {
		return err
	}
	for _, file := range stage.manifest.Files {
		owned, exists := stage.created[file.Temporary]
		if !exists {
			continue
		}
		current, err := snapshotFile(context.Background(), stage.root, file.Temporary)
		if err != nil || !current.exists || !owned.equal(current) {
			return errors.Join(ErrRecoveryRequired, stageError(file.Temporary, fmt.Errorf("owned temporary changed: %v", err)))
		}
		if err := stage.root.Remove(file.Temporary); err != nil {
			return errors.Join(ErrRecoveryRequired, err)
		}
		delete(stage.created, file.Temporary)
	}
	// Sync every planned parent even on retry: an earlier unlink may have
	// succeeded while its directory sync failed. Do not lose that obligation
	// merely because the temporary is no longer in the created set.
	synced := map[string]bool{}
	for _, file := range stage.manifest.Files {
		parent := path.Dir(file.Temporary)
		if file.Temporary == "" || synced[parent] {
			continue
		}
		if err := stage.syncDir(stage.root, parent); err != nil {
			return errors.Join(ErrRecoveryRequired, err)
		}
		synced[parent] = true
	}
	next := cloneRecord(*stage.lease.owner)
	next.Phase, next.CurrentPath, next.Preparation = "owned", "", nil
	if err := stage.lease.writeOwner(next); err != nil {
		return errors.Join(ErrRecoveryRequired, err)
	}
	stage.lease.staging = nil
	stage.aborted = true
	return stage.root.Close()
}
