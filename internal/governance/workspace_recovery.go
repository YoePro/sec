package governance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
)

var ErrWorkspaceActive = errors.New("workspace has an active reader or writer lease")

// WorkspaceLockStatus is an operational observation, not a ledger-validation
// certificate. A held OS lock is authoritative for live cooperating ownership;
// the recorded PID alone never authorizes stale-lock deletion or proves life.
type WorkspaceLockStatus struct {
	State    string          `json:"state"`
	Active   bool            `json:"active"`
	Action   string          `json:"action"`
	Owner    *WorkspaceOwner `json:"owner,omitempty"`
	Problems []string        `json:"problems,omitempty"`
}

type WorkspaceRecoveryResult struct {
	Action string `json:"action"`
	PublicationResult
}

type lockInspection struct {
	status WorkspaceLockStatus
	lease  *WorkspaceLease
	stage  *StagedWorkspace
}

func (inspection *lockInspection) close() {
	if inspection.stage != nil && (inspection.stage.tx == nil || !inspection.stage.tx.rootClosed) {
		_ = inspection.stage.root.Close()
	}
	if inspection.lease != nil {
		_ = inspection.lease.guard.Close()
	}
}

// InspectWorkspaceLock never creates/removes files and never waits on a live
// owner. When free, it holds the existing exclusive guard while reconciling the
// journal and actual files; active status makes no claim about a changing phase.
// Contract: governance/governance-schema-v2.md §§9–10, status and recovery.
func InspectWorkspaceLock(ctx context.Context, ledgerDir string) (WorkspaceLockStatus, error) {
	inspection, err := inspectWorkspaceLock(ctx, ledgerDir)
	if inspection != nil {
		defer inspection.close()
		return inspection.status, err
	}
	return WorkspaceLockStatus{}, err
}

// RecoverWorkspace re-inspects under exclusive OS ownership, then releases an
// abandoned initial owner, aborts staging, rolls back uncommitted publication,
// or finishes committed cleanup according to the durable decision. Unknown or
// ambiguous evidence is preserved, never guessed away. No live owner is stolen.
// Contract: governance/governance-schema-v2.md §10, explicit recovery.
func RecoverWorkspace(ctx context.Context, ledgerDir string) (WorkspaceRecoveryResult, error) {
	return operateWorkspaceLock(ctx, ledgerDir, false)
}

// ReleaseWorkspaceLock permits only a verified untouched initial owner or a
// clean lock. Staging/publication requires explicit recovery, even when its PID
// is dead. The persistent directory and guard inode are never unlinked.
// Contract: governance/governance-schema-v2.md §10, no blind unlock.
func ReleaseWorkspaceLock(ctx context.Context, ledgerDir string) (WorkspaceRecoveryResult, error) {
	return operateWorkspaceLock(ctx, ledgerDir, true)
}

func operateWorkspaceLock(ctx context.Context, ledgerDir string, releaseOnly bool) (WorkspaceRecoveryResult, error) {
	inspection, err := inspectWorkspaceLock(ctx, ledgerDir)
	if err != nil {
		return WorkspaceRecoveryResult{}, err
	}
	defer inspection.close()
	result := WorkspaceRecoveryResult{Action: inspection.status.Action}
	if inspection.status.Active {
		return result, ErrWorkspaceActive
	}
	if inspection.status.State == "blocked" {
		result.RecoveryRequired = true
		return result, fmt.Errorf("%w: %v", ErrRecoveryRequired, inspection.status.Problems)
	}
	if releaseOnly && inspection.status.Action != "none" && inspection.status.Action != "release" {
		result.RecoveryRequired = true
		return result, fmt.Errorf("%w: release refuses %s; use recover", ErrRecoveryRequired, inspection.status.Action)
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	lease, stage := inspection.lease, inspection.stage
	switch result.Action {
	case "none":
		return result, nil
	case "release":
		err := lease.Close()
		result.RecoveryRequired = err != nil
		return result, err
	case "abort-staging":
		if err := stage.Abort(); err != nil {
			result.RecoveryRequired = true
			return result, err
		}
		inspection.stage = nil // Abort closed its anchored root.
		err := lease.Close()
		result.RecoveryRequired = err != nil
		return result, err
	case "rollback":
		err := stage.tx.rollback()
		result.RolledBack, result.RecoveryRequired = stage.tx.rolledBack, err != nil
		return result, err
	case "finish-cleanup":
		publication, err := stage.tx.cleanup()
		result.PublicationResult = publication
		return result, err
	default:
		return result, ErrRecoveryRequired
	}
}

func inspectWorkspaceLock(ctx context.Context, ledgerDir string) (*lockInspection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ledgerDir == "" {
		return nil, fmt.Errorf("ledger directory must be supplied")
	}
	ledger, err := filepath.Abs(ledgerDir)
	if err == nil {
		ledger, err = filepath.EvalSymlinks(ledger)
	}
	if err != nil {
		return nil, err
	}
	inspection := &lockInspection{status: WorkspaceLockStatus{State: "unlocked", Action: "none"}}
	blocked := func(err error) (*lockInspection, error) {
		inspection.status.State, inspection.status.Action = "blocked", "none"
		inspection.status.Problems = []string{err.Error()}
		return inspection, nil
	}
	dir := filepath.Join(ledger, workspaceLockName)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return inspection, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return blocked(fmt.Errorf("lock path is not a real directory"))
	}
	guardPath := filepath.Join(dir, "guard")
	if info, err := os.Lstat(guardPath); err != nil || !info.Mode().IsRegular() {
		return blocked(fmt.Errorf("stable lock guard is missing or invalid: %v", err))
	}
	guard := flock.New(guardPath, flock.SetFlag(os.O_RDWR))
	locked, err := guard.TryLock()
	if err != nil {
		_ = guard.Close()
		return nil, err
	}
	if !locked {
		_ = guard.Close()
		inspection.status.State, inspection.status.Active = "active", true
		// Atomic owner updates allow a best-effort diagnostic snapshot only.
		if info, err := os.Lstat(filepath.Join(dir, "owner.json")); err == nil && info.Mode().IsRegular() {
			if raw, err := os.ReadFile(filepath.Join(dir, "owner.json")); err == nil {
				inspection.status.Owner, _ = readRecoveryOwner(raw)
			}
		}
		return inspection, nil
	}
	lease := &WorkspaceLease{guard: guard, dir: dir}
	inspection.lease = lease
	if err := checkLockArtifacts(dir, true); err != nil {
		return blocked(err)
	}
	ownerPath := filepath.Join(dir, "owner.json")
	info, err = os.Lstat(ownerPath)
	if errors.Is(err, os.ErrNotExist) {
		return inspection, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return blocked(fmt.Errorf("ownership record is not a regular file: %v", err))
	}
	raw, err := os.ReadFile(ownerPath)
	if err != nil {
		return blocked(err)
	}
	owner, err := readRecoveryOwner(raw)
	if err != nil {
		return blocked(err)
	}
	lease.owner, lease.ownerRaw = owner, raw
	inspection.status.Owner = clonePointer(owner)
	stage, action, err := planWorkspaceRecovery(ctx, lease)
	if err != nil {
		if ctx.Err() != nil {
			inspection.close()
			return nil, ctx.Err()
		}
		return blocked(err)
	}
	inspection.stage = stage
	lease.staging = stage
	inspection.status.State, inspection.status.Action = "interrupted", action
	return inspection, nil
}
