package governance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func lockTestContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func closeTestLease(t *testing.T, lease *WorkspaceLease) {
	t.Helper()
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

func expectLockBlocked(t *testing.T, acquire func(context.Context) (*WorkspaceLease, error)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	lease, err := acquire(ctx)
	if lease != nil {
		closeTestLease(t, lease)
		t.Fatal("incompatible lease was admitted")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected cancellable contention, got %v", err)
	}
}

// TestWorkspaceReaderWriterLeases checks simultaneous readers, exclusive
// writers, cancellable waiting, durable owner facts and stable guard identity.
// Contract: governance/governance-schema-v2.md §10.
func TestWorkspaceReaderWriterLeases(t *testing.T) {
	dir := t.TempDir()
	ctx := lockTestContext(t)
	r1, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Owner() != nil || r2.Owner() != nil {
		t.Fatal("readers must not fabricate writer ownership")
	}
	write := func(ctx context.Context) (*WorkspaceLease, error) {
		return AcquireWorkspaceWrite(ctx, dir, "test-update", []string{"governance/core.yaml", "missing-decisions.yaml"})
	}
	expectLockBlocked(t, write)
	closeTestLease(t, r1)
	expectLockBlocked(t, write)
	closeTestLease(t, r2)
	guardPath := filepath.Join(dir, workspaceLockName, "guard")
	before, err := os.Stat(guardPath)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := write(ctx)
	if err != nil {
		t.Fatal(err)
	}
	owner := writer.Owner()
	if owner.Version != 1 || owner.ProcessID != os.Getpid() || owner.OwnerToken == "" || owner.Operation != "test-update" || owner.Phase != "owned" || owner.CurrentPath != "" {
		t.Fatalf("missing acquisition facts: %+v", owner)
	}
	started, err := time.Parse(time.RFC3339Nano, owner.Started)
	if err != nil || !strings.HasSuffix(owner.Started, "Z") || time.Since(started) < 0 || time.Since(started) > time.Minute {
		t.Fatalf("invalid actual UTC acquisition time: %+v", owner)
	}
	raw, err := os.ReadFile(filepath.Join(dir, workspaceLockName, "owner.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted WorkspaceOwner
	if err := json.Unmarshal(raw, &persisted); err != nil || persisted.OwnerToken != owner.OwnerToken || len(persisted.AffectedFiles) != 2 {
		t.Fatalf("ownership was not persisted: %+v %v", persisted, err)
	}
	owner.AffectedFiles[0] = "changed"
	if writer.Owner().AffectedFiles[0] != "governance/core.yaml" {
		t.Fatal("owner snapshot aliases live facts")
	}
	expectLockBlocked(t, write)
	expectLockBlocked(t, func(ctx context.Context) (*WorkspaceLease, error) { return AcquireWorkspaceRead(ctx, dir) })
	closeTestLease(t, writer)
	closeTestLease(t, writer)
	if _, err := os.Stat(filepath.Join(dir, workspaceLockName, "owner.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ownership not released: %v", err)
	}
	after, err := os.Stat(guardPath)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("release replaced/unlinked the lock inode")
	}
	r3, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	closeTestLease(t, r3)
}

func TestWorkspaceLockInputAndArtifacts(t *testing.T) {
	for _, files := range [][]string{{"../outside"}, {"/absolute"}, {"a/../b"}, {"C:/host"}, {"a\\b"}, {"a", "a"}, {""}, {"."}} {
		dir := t.TempDir()
		if lease, err := AcquireWorkspaceWrite(lockTestContext(t), dir, "test", files); err == nil || lease != nil {
			t.Fatalf("accepted %q", files)
		}
		if _, err := os.Stat(filepath.Join(dir, workspaceLockName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("invalid input created lock artifacts")
		}
	}
	dir := t.TempDir()
	if _, err := AcquireWorkspaceWrite(lockTestContext(t), dir, " ", nil); err == nil {
		t.Fatal("accepted blank operation")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := AcquireWorkspaceRead(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, workspaceLockName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancelled acquisition created artifacts")
	}
	for _, artifact := range []string{"owner.json", "owner-torn.tmp", "unrelated.bak"} {
		t.Run(artifact, func(t *testing.T) {
			dir := t.TempDir()
			lock := filepath.Join(dir, workspaceLockName)
			if err := os.Mkdir(lock, 0700); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(lock, artifact)
			if err := os.WriteFile(file, []byte("unfinished or foreign"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, acquire := range []func() (*WorkspaceLease, error){
				func() (*WorkspaceLease, error) { return AcquireWorkspaceRead(lockTestContext(t), dir) },
				func() (*WorkspaceLease, error) { return AcquireWorkspaceWrite(lockTestContext(t), dir, "test", nil) },
			} {
				if lease, err := acquire(); !errors.Is(err, ErrRecoveryRequired) || lease != nil {
					t.Fatalf("discarded recovery evidence: %v", err)
				}
				if raw, err := os.ReadFile(file); err != nil || string(raw) != "unfinished or foreign" {
					t.Fatal("recovery artifact changed")
				}
			}
		})
	}
}

func TestWorkspaceLockRefusesForeignFilesystemObjects(t *testing.T) {
	for _, kind := range []string{"lock file", "guard directory", "guard symlink"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			lock := filepath.Join(dir, workspaceLockName)
			if kind == "lock file" {
				if err := os.WriteFile(lock, []byte("foreign"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.Mkdir(lock, 0700); err != nil {
					t.Fatal(err)
				}
				guard := filepath.Join(lock, "guard")
				if kind == "guard directory" {
					if err := os.Mkdir(guard, 0700); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Symlink("outside", guard); err != nil {
					t.Fatal(err)
				}
			}
			if lease, err := AcquireWorkspaceRead(lockTestContext(t), dir); lease != nil || !errors.Is(err, ErrRecoveryRequired) {
				t.Fatalf("adopted foreign lock object: %v", err)
			}
		})
	}
}

// TestWorkspaceLeaseRefusesBlindRelease simulates a transaction changing the
// persisted phase. Initial ownership release must not discard its journal.
func TestWorkspaceLeaseRefusesBlindRelease(t *testing.T) {
	dir := t.TempDir()
	writer, err := AcquireWorkspaceWrite(lockTestContext(t), dir, "test", []string{})
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, workspaceLockName, "owner.json")
	original, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(original), `"phase":"owned"`, `"phase":"installing"`, 1)
	if changed == string(original) {
		t.Fatal("test did not change phase")
	}
	if err := os.WriteFile(name, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("blind release: %v", err)
	}
	expectLockBlocked(t, func(ctx context.Context) (*WorkspaceLease, error) { return AcquireWorkspaceRead(ctx, dir) })
	if data, err := os.ReadFile(name); err != nil || string(data) != changed {
		t.Fatal("release erased changed phase")
	}
	// Restore only this synthetic fixture's original, verified ownership.
	if err := os.WriteFile(name, original, 0600); err != nil {
		t.Fatal(err)
	}
	closeTestLease(t, writer)
}

// TestWorkspaceReadWriteOverlap demonstrates logical atomicity for consumers
// holding the lease through every data read, rather than testing path absence.
func TestWorkspaceReadWriteOverlap(t *testing.T) {
	dir := t.TempDir()
	ctx := lockTestContext(t)
	for _, name := range []string{"first", "second"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writer, err := AcquireWorkspaceWrite(ctx, dir, "test-publication", []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "first"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reader, err := AcquireWorkspaceRead(ctx, dir)
			if err != nil {
				t.Error(err)
				return
			}
			defer func() {
				if err := reader.Close(); err != nil {
					t.Error(err)
				}
			}()
			for _, name := range []string{"first", "second"} {
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(data) != "new" {
					t.Errorf("observed half publication: %s %q %v", name, data, err)
				}
			}
		}()
	}
	if err := os.WriteFile(filepath.Join(dir, "second"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	closeTestLease(t, writer)
	wg.Wait()
}
