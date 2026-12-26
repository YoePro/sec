//go:build linux

package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func transactionFixture(t *testing.T, validator CandidateValidator) (string, *WorkspaceLease, *StagedWorkspace) {
	t.Helper()
	root, lease := stagingFixture(t, []string{"first.yaml", "second.yaml", "new.yaml", "gone.yaml"})
	if validator == nil {
		validator = func(context.Context, CandidateWorkspace) error { return nil }
	}
	stage, err := lease.StageWorkspace(lockTestContext(t), []string{"first.yaml", "second.yaml", "new.yaml", "gone.yaml", "stable.yaml"},
		[]WorkspaceChange{{Path: "first.yaml", Data: []byte("new first")}, {Path: "second.yaml", Data: []byte("new second")}, {Path: "new.yaml", Data: []byte("new file")}, {Path: "gone.yaml", Delete: true}}, validator)
	if err != nil {
		t.Fatal(err)
	}
	return root, lease, stage
}

func assertTransactionState(t *testing.T, root string, committed bool) {
	t.Helper()
	first, second := "old first", "old second"
	if committed {
		first, second = "new first", "new second"
	}
	assertStageOriginal(t, root, "first.yaml", first)
	assertStageOriginal(t, root, "second.yaml", second)
	assertStageOriginal(t, root, "stable.yaml", "unchanged")
	missing, present, content := "new.yaml", "gone.yaml", "remove me"
	if committed {
		missing, present, content = "gone.yaml", "new.yaml", "new file"
	}
	if _, err := os.Stat(filepath.Join(root, missing)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %s absent: %v", missing, err)
	}
	assertStageOriginal(t, root, present, content)
}

func TestWorkspacePublicationCommit(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run(map[bool]string{false: "cleanup", true: "keep-backups"}[keep], func(t *testing.T) {
			var root string
			validations := 0
			root, lease, stage := transactionFixture(t, func(_ context.Context, candidate CandidateWorkspace) error {
				validations++
				data, err := candidate.ReadFile("first.yaml")
				if err != nil || string(data) != "new first" {
					t.Fatal("validator did not receive new candidate", err)
				}
				if validations == 3 {
					// These are actual installed paths and retained originals, before
					// any commit decision, not just the temporary candidate view.
					assertTransactionState(t, root, true)
					assertStageOriginal(t, root, "first.yaml.bak", "old first")
					assertStageOriginal(t, root, "gone.yaml.bak", "remove me")
				}
				return nil
			})
			stage.fault = func(point, file string) error {
				if point == "after:install" && file == "first.yaml" {
					assertStageOriginal(t, root, "first.yaml", "new first")
					assertStageOriginal(t, root, "second.yaml", "old second")
					expectLockBlocked(t, func(ctx context.Context) (*WorkspaceLease, error) {
						return AcquireWorkspaceRead(ctx, filepath.Join(root, "governance"))
					})
				}
				return nil
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{KeepBackups: keep})
			if err != nil || result != (PublicationResult{Committed: true}) || validations != 3 {
				t.Fatalf("publication result %+v, %v, validations %d", result, err, validations)
			}
			assertTransactionState(t, root, true)
			for _, file := range stage.Manifest().Files {
				if file.Temporary != "" {
					if _, err := os.Stat(filepath.Join(root, file.Temporary)); !errors.Is(err, os.ErrNotExist) {
						t.Fatal("temporary remains", err)
					}
				}
				if keep && file.Path != "new.yaml" {
					if _, err := os.Stat(filepath.Join(root, file.Backup)); err != nil {
						t.Fatal(err)
					}
				} else if _, err := os.Stat(filepath.Join(root, file.Backup)); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("unexpected backup", err)
				}
			}
			if lease.Owner() != nil {
				t.Fatal("writer ownership not released")
			}
			reader, err := AcquireWorkspaceRead(lockTestContext(t), filepath.Join(root, "governance"))
			if err != nil {
				t.Fatal(err)
			}
			closeTestLease(t, reader)
			if _, err := stage.Publish(lockTestContext(t), PublishOptions{}); err == nil {
				t.Fatal("transaction republished")
			}
			if _, err := stage.FinishCleanup(); err != nil {
				t.Fatal("cleanup is not idempotent", err)
			}
		})
	}
}

func TestWorkspacePublicationRollbackFaults(t *testing.T) {
	for _, point := range []string{"journal:publishing", "sync:original", "journal:backing-up", "rename:backup", "after:backup", "sync:publication", "journal:installing", "rename:install", "after:install", "journal:installed", "journal:validating-installed", "validate:installed"} {
		t.Run(point, func(t *testing.T) {
			root, lease, stage := transactionFixture(t, nil)
			injected := errors.New("injected publication failure")
			fired := false
			stage.fault = func(event, file string) error {
				if !fired && event == point && (file == "second.yaml" || file == "") {
					fired = true
					return injected
				}
				return nil
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if !fired || !errors.Is(err, injected) || result != (PublicationResult{RolledBack: true}) {
				t.Fatalf("rollback: %+v %v, fired %v", result, err, fired)
			}
			assertTransactionState(t, root, false)
			if lease.Owner() != nil {
				t.Fatal("successful rollback did not release ownership")
			}
			for _, file := range stage.Manifest().Files {
				if _, err := os.Stat(filepath.Join(root, file.Backup)); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("original not restored from backup")
				}
			}
		})
	}
}

func TestWorkspaceInstalledValidatorFailure(t *testing.T) {
	calls := 0
	rejected := errors.New("installed validation rejected")
	root, _, stage := transactionFixture(t, func(context.Context, CandidateWorkspace) error {
		calls++
		if calls == 3 {
			return rejected
		}
		return nil
	})
	result, err := stage.Publish(lockTestContext(t), PublishOptions{})
	if !errors.Is(err, rejected) || !result.RolledBack || result.Committed {
		t.Fatal(result, err)
	}
	assertTransactionState(t, root, false)
}

func TestWorkspaceBackupAppearingAfterPreflight(t *testing.T) {
	root, _, stage := transactionFixture(t, nil)
	fired := false
	stage.fault = func(point, file string) error {
		if point == "rename:backup" && file == "first.yaml" && !fired {
			fired = true
			return os.WriteFile(filepath.Join(root, "first.yaml.bak"), []byte("foreign backup"), 0600)
		}
		return nil
	}
	result, err := stage.Publish(lockTestContext(t), PublishOptions{})
	if err == nil || !result.RolledBack || !fired {
		t.Fatal(result, err)
	}
	assertTransactionState(t, root, false)
	assertStageOriginal(t, root, "first.yaml.bak", "foreign backup")
}

func TestWorkspaceDestinationAppearingAfterBackup(t *testing.T) {
	root, _, stage := transactionFixture(t, nil)
	stage.fault = func(point, file string) error {
		if point == "rename:install" && file == "first.yaml" {
			return os.WriteFile(filepath.Join(root, "first.yaml"), []byte("foreign destination"), 0600)
		}
		return nil
	}
	result, err := stage.Publish(lockTestContext(t), PublishOptions{})
	if err == nil || !result.RecoveryRequired || result.Committed || result.RolledBack {
		t.Fatal("foreign destination was overwritten", result, err)
	}
	assertStageOriginal(t, root, "first.yaml", "foreign destination")
	assertStageOriginal(t, root, "first.yaml.bak", "old first")
	assertStageOriginal(t, root, "second.yaml", "old second")
}
