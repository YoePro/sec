//go:build linux

package governance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func readTransactionOwner(t *testing.T, root string) WorkspaceOwner {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "governance", workspaceLockName, "owner.json"))
	if err != nil {
		t.Fatal(err)
	}
	var owner WorkspaceOwner
	if err := json.Unmarshal(raw, &owner); err != nil {
		t.Fatal(err)
	}
	return owner
}

// TestWorkspacePostcommitCleanupFailures checks that durable commit is never
// reversed, including removal completed before sync and ownership unlink before
// release sync/unlock. Same-process retries complete only outstanding cleanup.
func TestWorkspacePostcommitCleanupFailures(t *testing.T) {
	for _, point := range []string{"after:commit", "journal:cleaning-committed", "remove:backup", "after:remove-backup", "sync:cleanup", "journal:cleanup-complete", "release:owner", "sync:lock-release", "release:root", "release:guard"} {
		t.Run(point, func(t *testing.T) {
			root, lease, stage := transactionFixture(t, nil)
			injected := errors.New("injected committed cleanup failure")
			fired := false
			stage.fault = func(event, _ string) error {
				if !fired && event == point {
					fired = true
					return injected
				}
				return nil
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if !fired || !errors.Is(err, injected) || !errors.Is(err, ErrCleanupPending) || !result.Committed || !result.CleanupPending || result.RolledBack || result.CommitUncertain {
				t.Fatalf("wrong postcommit classification %+v %v, fired %v", result, err, fired)
			}
			assertTransactionState(t, root, true)
			if err := stage.tx.rollback(); !errors.Is(err, ErrRecoveryRequired) {
				t.Fatal("allowed postcommit rollback", err)
			}
			if err := stage.Abort(); err == nil {
				t.Fatal("ordinary staging abort accepted during commit cleanup")
			}
			expectLockBlocked(t, func(ctx context.Context) (*WorkspaceLease, error) {
				return AcquireWorkspaceRead(ctx, filepath.Join(root, "governance"))
			})
			result, err = stage.FinishCleanup()
			if err != nil || result != (PublicationResult{Committed: true}) {
				t.Fatal("cleanup retry failed", result, err)
			}
			assertTransactionState(t, root, true)
			if lease.Owner() != nil {
				t.Fatal("cleanup retry did not release ownership")
			}
			reader, err := AcquireWorkspaceRead(lockTestContext(t), filepath.Join(root, "governance"))
			if err != nil {
				t.Fatal(err)
			}
			closeTestLease(t, reader)
		})
	}
}

func TestWorkspaceFailedRollbackRetainsRecovery(t *testing.T) {
	root, lease, stage := transactionFixture(t, nil)
	publishErr, rollbackErr := errors.New("stop publication"), errors.New("stop restore")
	stage.fault = func(event, file string) error {
		if event == "rename:install" && file == "second.yaml" {
			return publishErr
		}
		if event == "rename:restore" {
			return rollbackErr
		}
		return nil
	}
	result, err := stage.Publish(lockTestContext(t), PublishOptions{})
	if !errors.Is(err, publishErr) || !errors.Is(err, rollbackErr) || !result.RecoveryRequired || result.Committed || result.RolledBack {
		t.Fatal(result, err)
	}
	owner := readTransactionOwner(t, root)
	if owner.Transaction == nil || owner.Transaction.Committed || owner.Phase != "restoring" {
		t.Fatalf("lost incomplete rollback journal: %+v", owner)
	}
	assertStageOriginal(t, root, "first.yaml.bak", "old first")
	assertStageOriginal(t, root, "second.yaml.bak", "old second")
	if err := lease.Close(); !errors.Is(err, ErrStagingActive) {
		t.Fatal("blind release after failed rollback", err)
	}
	if _, err := stage.FinishCleanup(); err == nil {
		t.Fatal("treated rollback as committed cleanup")
	}
}

func TestWorkspaceCommitAcknowledgementFailure(t *testing.T) {
	root, lease, stage := transactionFixture(t, nil)
	injected := errors.New("commit acknowledgement interrupted")
	stage.fault = func(event, _ string) error {
		if event == "after-journal:committed" {
			return injected
		}
		return nil
	}
	result, err := stage.Publish(lockTestContext(t), PublishOptions{})
	if !errors.Is(err, injected) || !result.CommitUncertain || !result.RecoveryRequired || result.Committed || result.RolledBack {
		t.Fatal("unacknowledged commit was guessed", result, err)
	}
	owner := readTransactionOwner(t, root)
	if owner.Transaction == nil || !owner.Transaction.Committed {
		t.Fatal("lost actual durable decision")
	}
	assertTransactionState(t, root, true)
	assertStageOriginal(t, root, "first.yaml.bak", "old first")
	if err := lease.Close(); !errors.Is(err, ErrStagingActive) {
		t.Fatal("released uncertain commit", err)
	}
	if _, err := stage.FinishCleanup(); err == nil {
		t.Fatal("guessed acknowledgement instead of requiring recovery")
	}
}

func TestWorkspaceCleanupDoesNotRemoveForeignBackup(t *testing.T) {
	root, _, stage := transactionFixture(t, nil)
	stage.fault = func(event, _ string) error {
		if event == "after:commit" {
			return os.WriteFile(filepath.Join(root, "first.yaml.bak"), []byte("foreign"), 0600)
		}
		return nil
	}
	result, err := stage.Publish(lockTestContext(t), PublishOptions{})
	if err == nil || !result.Committed || !result.CleanupPending {
		t.Fatal(result, err)
	}
	assertTransactionState(t, root, true)
	assertStageOriginal(t, root, "first.yaml.bak", "foreign")
	abandonTestLease(t, stage.lease)
	if _, err := RecoverWorkspace(lockTestContext(t), filepath.Join(root, "governance")); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatal("recovery adopted foreign backup", err)
	}
	assertStageOriginal(t, root, "first.yaml.bak", "foreign")
}

func TestWorkspaceCancellationAcrossCommit(t *testing.T) {
	for _, afterCommit := range []bool{false, true} {
		root, _, stage := transactionFixture(t, nil)
		ctx, cancel := context.WithCancel(lockTestContext(t))
		stop := "after:install"
		if afterCommit {
			stop = "after:commit"
		}
		stage.fault = func(event, _ string) error {
			if event == stop {
				cancel()
			}
			return nil
		}
		result, err := stage.Publish(ctx, PublishOptions{})
		cancel()
		if afterCommit {
			if err != nil || !result.Committed || result.CleanupPending {
				t.Fatal("cancelled committed cleanup", result, err)
			}
		} else if !errors.Is(err, context.Canceled) || !result.RolledBack || result.Committed {
			t.Fatal("cancelled rollback", result, err)
		}
		assertTransactionState(t, root, afterCommit)
	}
}
