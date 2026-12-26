package governance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"
)

// ErrRecoveryRequired means operational evidence must be inspected by recovery;
// neither a reader nor a new writer may silently discard it and proceed.
var ErrRecoveryRequired = errors.New("workspace lock requires recovery")

const workspaceLockName = "yamlstatus.lock"

// WorkspaceLease holds one kernel reader/writer lock for its entire lifetime.
// The persistent directory and guard inode are never unlinked: replacing the
// locked inode would allow two unrelated groups of lock holders. owner.json is
// instead atomically published beside it. This operational directory is not a
// governance fragment or a schema-dependent transaction journal.
// Contract: governance/governance-schema-v2.md §10; implementation plan V2-02.
type WorkspaceLease struct {
	mu          sync.Mutex
	guard       *flock.Flock
	dir         string
	owner       *WorkspaceOwner
	ownerRaw    []byte
	released    bool
	staging     *StagedWorkspace
	recordFault func(point, file string) error
}

// WorkspaceOwner records actual acquisition facts, independent of data schema.
// AffectedFiles and CurrentPath use repository-relative slash paths. The owner
// token distinguishes acquisitions even if the OS later reuses a process ID.
// Acquisition starts in phase "owned"; preparation and publication journals
// record their durable phases. General interrupted-owner recovery is separate.
type WorkspaceOwner struct {
	Version       int                 `json:"version"`
	Operation     string              `json:"operation"`
	ProcessID     int                 `json:"process_id"`
	OwnerToken    string              `json:"owner_token"`
	Started       string              `json:"started"`
	AffectedFiles []string            `json:"affected_files"`
	CurrentPath   string              `json:"current_path,omitempty"`
	Phase         string              `json:"phase"`
	Preparation   *StagingManifest    `json:"preparation,omitempty"`
	Transaction   *TransactionJournal `json:"transaction,omitempty"`
}

// AcquireWorkspaceRead takes a shared lease before inspecting any ledger data.
// It waits cancellably behind a live writer, and refuses abandoned ownership
// or incomplete metadata. Readers may coexist but cannot race a cooperating
// writer's publication. Only operational lock artifacts may be created here.
// Contract: governance/governance-schema-v2.md §10, reader coordination.
func AcquireWorkspaceRead(ctx context.Context, ledgerDir string) (*WorkspaceLease, error) {
	return acquireWorkspaceLease(ctx, ledgerDir, nil)
}

// AcquireWorkspaceWrite takes exclusive ownership and durably records it before
// returning. No original data is staged or changed by this API. Existing owner
// metadata, even from a dead process, is recovery evidence, never a free lock.
// Contract: governance/governance-schema-v2.md §10, acquisition and recovery.
func AcquireWorkspaceWrite(ctx context.Context, ledgerDir, operation string, affectedFiles []string) (*WorkspaceLease, error) {
	if strings.TrimSpace(operation) == "" {
		return nil, fmt.Errorf("workspace operation must be nonempty")
	}
	seen := make(map[string]bool, len(affectedFiles))
	for _, name := range affectedFiles {
		if !cleanOperationalPath(name) || seen[name] {
			return nil, fmt.Errorf("affected files must be unique clean repository-relative paths: %q", name)
		}
		seen[name] = true
	}
	owner := &WorkspaceOwner{
		Version: 1, Operation: operation, ProcessID: os.Getpid(), Phase: "owned",
		AffectedFiles: append([]string{}, affectedFiles...),
	}
	return acquireWorkspaceLease(ctx, ledgerDir, owner)
}

func cleanOperationalPath(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.HasPrefix(name, "../") &&
		!path.IsAbs(name) && path.Clean(name) == name && !strings.ContainsAny(name, "\\:\x00")
}

func acquireWorkspaceLease(ctx context.Context, ledgerDir string, owner *WorkspaceOwner) (*WorkspaceLease, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ledgerDir == "" {
		return nil, fmt.Errorf("ledger directory must be supplied")
	}
	ledgerDir, err := filepath.Abs(ledgerDir)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(ledgerDir); err != nil {
		return nil, fmt.Errorf("open ledger directory: %w", err)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("ledger path must be a directory")
	}
	ledgerDir, err = filepath.EvalSymlinks(ledgerDir)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(ledgerDir, workspaceLockName)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("create workspace lock: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: lock path is not a real directory", ErrRecoveryRequired)
	}
	guardPath := filepath.Join(dir, "guard")
	if info, err := os.Lstat(guardPath); err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: guard is not a regular file", ErrRecoveryRequired)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	guard := flock.New(guardPath, flock.SetPermissions(0600))
	var locked bool
	if owner == nil {
		locked, err = guard.TryRLockContext(ctx, 10*time.Millisecond)
	} else {
		locked, err = guard.TryLockContext(ctx, 10*time.Millisecond)
	}
	if err != nil || !locked {
		return nil, errors.Join(err, guard.Close())
	}
	lease := &WorkspaceLease{guard: guard, dir: dir, owner: owner}
	if err = checkLockArtifacts(dir, false); err == nil && owner != nil {
		// Persist the lock directory and its stable guard before ownership can
		// authorize any later data mutation. Unsupported fsync fails closed.
		err = syncLockDirectory(ledgerDir)
		if err == nil {
			err = lease.publishOwner()
		}
	}
	if err != nil {
		return nil, errors.Join(err, guard.Close())
	}
	return lease, nil
}

// Owner returns a detached ownership record, or nil for a shared reader.
func (lease *WorkspaceLease) Owner() *WorkspaceOwner {
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.owner == nil {
		return nil
	}
	owner := cloneRecord(*lease.owner)
	return &owner
}

// Close releases this lease, not an arbitrary process's lock. A writer may
// remove only its unchanged initial ownership record; a changed phase, foreign
// owner or interrupted update is recovery-required. Failure preserves evidence
// and the kernel lease. Readers simply release their shared lock.
// Contract: governance/governance-schema-v2.md §10, no blind unlock.
func (lease *WorkspaceLease) Close() error {
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.released {
		return nil
	}
	if lease.staging != nil {
		return ErrStagingActive
	}
	if lease.owner != nil {
		if lease.owner.Phase != "owned" {
			return ErrRecoveryRequired
		}
		if err := lease.removeOwner(); err != nil {
			return err
		}
		lease.owner = nil
	}
	if err := lease.guard.Close(); err != nil {
		return err
	}
	lease.released = true
	return nil
}
