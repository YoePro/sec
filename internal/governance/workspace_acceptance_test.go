//go:build linux

package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestWorkspaceStagingIOAcceptance injects at actual create/write/mode/sync/
// close/directory-sync boundaries, including a physically torn write. Original
// bytes stay in place and owned partial output is cleaned before release.
func TestWorkspaceStagingIOAcceptance(t *testing.T) {
	for _, point := range []string{"file-create", "file-write", "file-mode", "file-sync", "file-close", "directory-sync"} {
		t.Run(point, func(t *testing.T) {
			root, lease := stagingFixture(t, []string{"first.yaml"})
			stage, err := lease.beginStaging(lockTestContext(t), []string{"first.yaml", "stable.yaml"}, []WorkspaceChange{{Path: "first.yaml", Data: []byte("new")}}, func(context.Context, CandidateWorkspace) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			injected := errors.New("injected staging IO failure")
			fired := false
			stage.ioFault = func(event, file string) error {
				if event != point || fired {
					return nil
				}
				fired = true
				if point == "file-write" {
					if err := os.WriteFile(filepath.Join(root, file), []byte("{"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return injected
			}
			if err := stage.prepare(lockTestContext(t)); !errors.Is(err, injected) || !fired {
				t.Fatal("did not reject failed staged output", err)
			}
			if err := stage.Abort(); err != nil {
				t.Fatal("did not clean owned partial output", err)
			}
			assertStageOriginal(t, root, "first.yaml", "old first")
			assertStageOriginal(t, root, "stable.yaml", "unchanged")
			closeTestLease(t, lease)
		})
	}
}

// TestWorkspaceJournalIOAcceptance injects real owner-update failures after the
// first installed file, when original backups are already essential. A valid
// authoritative journal permits rollback; torn/unknown evidence is preserved
// with explicit recovery-required status instead of guessed success.
func TestWorkspaceJournalIOAcceptance(t *testing.T) {
	for _, point := range []string{"file-create", "file-write", "file-sync", "file-close", "file-rename", "directory-sync"} {
		t.Run(point, func(t *testing.T) {
			root, lease, stage := transactionFixture(t, nil)
			injected := errors.New("injected journal IO failure")
			armed, fired := false, false
			stage.fault = func(event, file string) error {
				if event == "after:install" && file == "first.yaml" {
					armed = true
				}
				return nil
			}
			lease.recordFault = func(event, file string) error {
				if !armed || fired || event != point {
					return nil
				}
				fired = true
				if point == "file-write" {
					if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return injected
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if !fired || !errors.Is(err, injected) || result.Committed {
				t.Fatal("failed journal was accepted", result, err)
			}
			if result.RolledBack && !result.RecoveryRequired {
				assertTransactionState(t, root, false)
				return
			}
			if !result.RecoveryRequired {
				t.Fatal("unrestored failure lost recovery signal", result)
			}
			for name, original := range map[string]string{"first.yaml": "old first", "second.yaml": "old second", "gone.yaml": "remove me"} {
				data, err := os.ReadFile(filepath.Join(root, name))
				if err != nil || string(data) != original {
					assertStageOriginal(t, root, name+".bak", original)
				}
			}
			abandonTestLease(t, lease)
			ledger := filepath.Join(root, "governance")
			status, err := InspectWorkspaceLock(lockTestContext(t), ledger)
			if err != nil {
				t.Fatal(err)
			}
			if status.State == "interrupted" {
				if _, err := RecoverWorkspace(lockTestContext(t), ledger); err != nil {
					t.Fatal("valid receipt could not recover", err)
				}
				assertTransactionState(t, root, false)
			} else if status.State == "blocked" {
				ownerPath := filepath.Join(ledger, workspaceLockName, "owner.json")
				before, err := os.ReadFile(ownerPath)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := RecoverWorkspace(lockTestContext(t), ledger); !errors.Is(err, ErrRecoveryRequired) {
					t.Fatal("guessed recovery from torn journal", err)
				}
				after, err := os.ReadFile(ownerPath)
				if err != nil || string(after) != string(before) {
					t.Fatal("recovery destroyed ambiguous evidence", err)
				}
			} else {
				t.Fatal("incomplete journal failure appears unlocked", status)
			}
		})
	}
}

func TestWorkspaceEveryReplacementFailure(t *testing.T) {
	for _, file := range []string{"first.yaml", "second.yaml", "new.yaml", "gone.yaml"} {
		for _, point := range []string{"rename:backup", "after:backup", "rename:install", "after:install", "journal:installed"} {
			if (file == "new.yaml" && (point == "rename:backup" || point == "after:backup")) || (file == "gone.yaml" && (point == "rename:install" || point == "after:install")) {
				continue
			}
			t.Run(file+"/"+point, func(t *testing.T) {
				root, _, stage := transactionFixture(t, nil)
				injected := errors.New("per-file failure")
				fired := false
				stage.fault = func(event, current string) error {
					if !fired && event == point && current == file {
						fired = true
						return injected
					}
					return nil
				}
				result, err := stage.Publish(lockTestContext(t), PublishOptions{})
				if !fired || !errors.Is(err, injected) || result != (PublicationResult{RolledBack: true}) {
					t.Fatal("per-file error was not rolled back", result, err)
				}
				assertTransactionState(t, root, false)
			})
		}
	}
}

func TestWorkspaceRollbackFailureRecoveryMatrix(t *testing.T) {
	for _, point := range []string{"journal:rolling-back", "journal:restoring", "remove:installed", "rename:restore", "sync:rollback", "journal:restored", "journal:rolled-back", "remove:temporary"} {
		t.Run(point, func(t *testing.T) {
			root, lease, stage := transactionFixture(t, nil)
			publicationErr, rollbackErr := errors.New("publication stopped"), errors.New("rollback interrupted")
			fired := false
			stage.fault = func(event, file string) error {
				if event == "rename:install" && file == "second.yaml" {
					return publicationErr
				}
				if event == point && !fired {
					fired = true
					return rollbackErr
				}
				return nil
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if !fired || !errors.Is(err, publicationErr) || !errors.Is(err, rollbackErr) || !result.RecoveryRequired || result.Committed {
				t.Fatal("rollback interruption was hidden", result, err)
			}
			abandonTestLease(t, lease)
			resultAfter, err := RecoverWorkspace(lockTestContext(t), filepath.Join(root, "governance"))
			if err != nil || !resultAfter.RolledBack || resultAfter.Committed {
				t.Fatal("could not resume verified rollback", resultAfter, err)
			}
			assertTransactionState(t, root, false)
		})
	}
}
