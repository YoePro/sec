//go:build linux

package governance

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkspacePublicationProcessHelper(t *testing.T) {
	root := os.Getenv("SEC_GOVERNANCE_PUBLISH_TEST_ROOT")
	if root == "" {
		return
	}
	stop := strings.SplitN(os.Getenv("SEC_GOVERNANCE_PUBLISH_STOP"), "|", 2)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lease, err := AcquireWorkspaceWrite(ctx, filepath.Join(root, "governance"), "publish-test", []string{"first.yaml", "second.yaml", "new.yaml", "gone.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	stage, err := lease.StageWorkspace(ctx, []string{"first.yaml", "second.yaml", "new.yaml", "gone.yaml", "stable.yaml"},
		[]WorkspaceChange{{Path: "first.yaml", Data: []byte("new first")}, {Path: "second.yaml", Data: []byte("new second")}, {Path: "new.yaml", Data: []byte("new file")}, {Path: "gone.yaml", Delete: true}},
		func(context.Context, CandidateWorkspace) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	stage.fault = func(event, file string) error {
		if len(stop) == 2 && (stop[0] == "after-journal:restoring" || stop[0] == "after-journal:restored") && event == "validate:installed" {
			return errors.New("force rollback for process-death test")
		}
		if len(stop) == 2 && event == stop[0] && file == stop[1] {
			fmt.Println("stopped")
			_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
			return errors.New("test should have killed the publisher")
		}
		return nil
	}
	_, err = stage.Publish(ctx, PublishOptions{})
	t.Fatalf("helper did not stop at selected boundary: %v", err)
}

// TestWorkspacePublicationProcessDeath leaves real interrupted intents at the
// first backup/install, last install, durable commit and cleanup unlink. It
// proves recoverable originals and an explicit commit decision survive process
// death without treating OS unlock as completed transaction recovery.
func TestWorkspacePublicationProcessDeath(t *testing.T) {
	for _, stop := range []string{"after:backup|first.yaml", "after:install|first.yaml", "after-journal:installed|gone.yaml", "after-journal:restoring|second.yaml", "after-journal:restored|second.yaml", "after:commit|", "after:remove-backup|first.yaml.bak", "release:owner|", "sync:lock-release|"} {
		t.Run(stop, func(t *testing.T) {
			root, lease := stagingFixture(t, nil)
			closeTestLease(t, lease)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkspacePublicationProcessHelper$")
			command.Env = append(os.Environ(), "SEC_GOVERNANCE_PUBLISH_TEST_ROOT="+root, "SEC_GOVERNANCE_PUBLISH_STOP="+stop)
			command.Stderr = os.Stderr
			input, err := command.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			output, err := command.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			defer command.Process.Kill()
			line, err := bufio.NewReader(output).ReadString('\n')
			if err != nil || line != "stopped\n" {
				t.Fatalf("publisher failed before boundary: %q %v", line, err)
			}
			if err := command.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := command.Wait(); err == nil {
				t.Fatal("expected killed publisher")
			}
			if stop == "sync:lock-release|" {
				// Owner unlink follows durable data/cleanup. Its absence after a
				// killed process is safe; no marker is fabricated just to recover.
				assertTransactionState(t, root, true)
				status, err := InspectWorkspaceLock(lockTestContext(t), filepath.Join(root, "governance"))
				if err != nil || status.State != "unlocked" {
					t.Fatal(status, err)
				}
				return
			}
			owner := readTransactionOwner(t, root)
			committed := strings.HasPrefix(stop, "after:commit|") || strings.HasPrefix(stop, "after:remove-backup|") || stop == "release:owner|"
			if owner.Transaction == nil || owner.Transaction.Committed != committed || len(owner.Transaction.Files) != 4 {
				t.Fatalf("lost transaction decision/plan: %+v", owner)
			}
			if committed {
				assertTransactionState(t, root, true)
			} else {
				for name, original := range map[string]string{"first.yaml": "old first", "second.yaml": "old second", "gone.yaml": "remove me"} {
					data, err := os.ReadFile(filepath.Join(root, name))
					if err != nil || string(data) != original {
						assertStageOriginal(t, root, name+".bak", original)
					}
				}
			}
			for _, file := range owner.Transaction.Files {
				if file.Path == "" || file.Backup != file.Path+".bak" || file.Original.Path != file.Path || (!file.Delete && file.ReplacementSHA256 == "") {
					t.Fatalf("incomplete durable recovery record: %+v", file)
				}
			}
			reader, err := AcquireWorkspaceRead(lockTestContext(t), filepath.Join(root, "governance"))
			if reader != nil || !errors.Is(err, ErrRecoveryRequired) {
				t.Fatal("opened unrecovered transaction", err)
			}
			status, err := InspectWorkspaceLock(lockTestContext(t), filepath.Join(root, "governance"))
			want := "rollback"
			if committed {
				want = "finish-cleanup"
			}
			if err != nil || status.State != "interrupted" || status.Action != want {
				t.Fatalf("recovery status %+v %v", status, err)
			}
			if _, err := ReleaseWorkspaceLock(lockTestContext(t), filepath.Join(root, "governance")); !errors.Is(err, ErrRecoveryRequired) {
				t.Fatal("ordinary release discarded incomplete work", err)
			}
			result, err := RecoverWorkspace(lockTestContext(t), filepath.Join(root, "governance"))
			if err != nil || result.Action != want || result.Committed != committed || result.RolledBack == committed {
				t.Fatalf("recovery result %+v %v", result, err)
			}
			assertTransactionState(t, root, committed)
			reader, err = AcquireWorkspaceRead(lockTestContext(t), filepath.Join(root, "governance"))
			if err != nil {
				t.Fatal("successful recovery did not release ownership", err)
			}
			closeTestLease(t, reader)
			if repeated, err := RecoverWorkspace(lockTestContext(t), filepath.Join(root, "governance")); err != nil || repeated.Action != "none" {
				t.Fatal("recovery was not idempotent", repeated, err)
			}
		})
	}
}
