//go:build linux

package governance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func abandonTestLease(t *testing.T, lease *WorkspaceLease) {
	t.Helper()
	if err := lease.guard.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceRecoveryStatusAndRelease(t *testing.T) {
	ledger := t.TempDir()
	status, err := InspectWorkspaceLock(lockTestContext(t), ledger)
	if err != nil || status.State != "unlocked" {
		t.Fatal(status, err)
	}
	if entries, err := os.ReadDir(ledger); err != nil || len(entries) != 0 {
		t.Fatal("status created operational files", err)
	}
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "release-test", []string{"first.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	for _, operate := range []func(context.Context, string) (WorkspaceRecoveryResult, error){RecoverWorkspace, ReleaseWorkspaceLock} {
		if _, err := operate(lockTestContext(t), ledger); !errors.Is(err, ErrWorkspaceActive) {
			t.Fatal("stole active ownership", err)
		}
	}
	status, err = InspectWorkspaceLock(lockTestContext(t), ledger)
	if err != nil || !status.Active || status.Owner == nil || status.Owner.Operation != "release-test" {
		t.Fatal(status, err)
	}
	abandonTestLease(t, lease)
	// The recorded PID is deliberately still alive: it alone is neither proof
	// of active lock ownership nor authorization to discard recovery evidence.
	status, err = InspectWorkspaceLock(lockTestContext(t), ledger)
	if err != nil || status.Active || status.Action != "release" || status.Owner.ProcessID != os.Getpid() {
		t.Fatal(status, err)
	}
	if result, err := ReleaseWorkspaceLock(lockTestContext(t), ledger); err != nil || result.Action != "release" {
		t.Fatal(result, err)
	}
	if _, err := os.Stat(filepath.Join(ledger, workspaceLockName, "guard")); err != nil {
		t.Fatal("release removed stable guard", err)
	}
}

func TestWorkspaceRecoveryRefusesMalformedEvidence(t *testing.T) {
	for name, mutate := range map[string]func(string) string{
		"truncated":             func(string) string { return `{"version":` },
		"duplicate":             func(raw string) string { return strings.Replace(raw, `"version":1`, `"version":1,"version":1`, 1) },
		"unknown":               func(raw string) string { return strings.Replace(raw, `"version":1`, `"version":1,"extension":true`, 1) },
		"case alias":            func(raw string) string { return strings.Replace(raw, `"version":1`, `"version":1,"Version":1`, 1) },
		"JSON trailing comment": func(raw string) string { return raw + " # not JSON" },
		"null":                  func(raw string) string { return strings.Replace(raw, `"phase":"owned"`, `"phase":null`, 1) },
		"unsupported":           func(raw string) string { return strings.Replace(raw, `"version":1`, `"version":99`, 1) },
		"missing process": func(raw string) string {
			var value map[string]any
			_ = json.Unmarshal([]byte(raw), &value)
			delete(value, "process_id")
			out, _ := json.Marshal(value)
			return string(out)
		},
		"escaping path": func(raw string) string { return strings.Replace(raw, `"first.yaml"`, `"../outside"`, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			ledger := t.TempDir()
			lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "test", []string{"first.yaml"})
			if err != nil {
				t.Fatal(err)
			}
			ownerPath := filepath.Join(ledger, workspaceLockName, "owner.json")
			original, err := os.ReadFile(ownerPath)
			if err != nil {
				t.Fatal(err)
			}
			abandonTestLease(t, lease)
			bad := mutate(string(original))
			if err := os.WriteFile(ownerPath, []byte(bad), 0600); err != nil {
				t.Fatal(err)
			}
			status, err := InspectWorkspaceLock(lockTestContext(t), ledger)
			if err != nil || status.State != "blocked" || len(status.Problems) == 0 {
				t.Fatal(status, err)
			}
			if _, err := RecoverWorkspace(lockTestContext(t), ledger); !errors.Is(err, ErrRecoveryRequired) {
				t.Fatal("guessed recovery of malformed evidence", err)
			}
			if raw, err := os.ReadFile(ownerPath); err != nil || string(raw) != bad {
				t.Fatal("malformed evidence changed")
			}
		})
	}
}

func TestWorkspaceRecoveryIdenticalReplacement(t *testing.T) {
	root, lease := stagingFixture(t, []string{"first.yaml"})
	stage, err := lease.StageWorkspace(lockTestContext(t), []string{"first.yaml"}, []WorkspaceChange{{Path: "first.yaml", Data: []byte("old first")}}, func(context.Context, CandidateWorkspace) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	stage.fault = func(point, _ string) error {
		if point == "after-journal:committed" {
			return errors.New("lost acknowledgement")
		}
		return nil
	}
	if result, err := stage.Publish(lockTestContext(t), PublishOptions{}); err == nil || !result.CommitUncertain {
		t.Fatal(result, err)
	}
	abandonTestLease(t, lease)
	result, err := RecoverWorkspace(lockTestContext(t), filepath.Join(root, "governance"))
	if err != nil || !result.Committed || result.Action != "finish-cleanup" {
		t.Fatal("could not distinguish identical old/new bytes", result, err)
	}
	assertStageOriginal(t, root, "first.yaml", "old first")
}

func TestWorkspaceRecoveryRefusesMissingCommitPolicy(t *testing.T) {
	root, lease, stage := transactionFixture(t, nil)
	stage.fault = func(point, _ string) error {
		if point == "after-journal:committed" {
			return errors.New("unacknowledged commit")
		}
		return nil
	}
	if _, err := stage.Publish(lockTestContext(t), PublishOptions{KeepBackups: true}); err == nil {
		t.Fatal("expected interrupted acknowledgement")
	}
	abandonTestLease(t, lease)
	ownerPath := filepath.Join(root, "governance", workspaceLockName, "owner.json")
	raw, err := os.ReadFile(ownerPath)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(raw), `"keep_backups":true,`, "", 1)
	if bad == string(raw) {
		t.Fatal("fixture did not remove policy")
	}
	if err := os.WriteFile(ownerPath, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverWorkspace(lockTestContext(t), filepath.Join(root, "governance")); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatal("guessed missing keep-backups policy", err)
	}
	assertStageOriginal(t, root, "first.yaml.bak", "old first")
	assertTransactionState(t, root, true)
}

func TestWorkspaceRecoveryPreservesForeignAndTornFiles(t *testing.T) {
	for _, kind := range []string{"torn-owner", "changed-temporary", "missing-identity"} {
		t.Run(kind, func(t *testing.T) {
			root, lease := stagingFixture(t, []string{"first.yaml"})
			stage, err := lease.StageWorkspace(lockTestContext(t), []string{"first.yaml"}, []WorkspaceChange{{Path: "first.yaml", Data: []byte("new")}}, func(context.Context, CandidateWorkspace) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			ledger := filepath.Join(root, "governance")
			ownerPath := filepath.Join(ledger, workspaceLockName, "owner.json")
			switch kind {
			case "torn-owner":
				err = os.WriteFile(filepath.Join(ledger, workspaceLockName, "owner-unknown.tmp"), []byte("{"), 0600)
			case "changed-temporary":
				err = os.WriteFile(filepath.Join(root, stage.Manifest().Files[0].Temporary), []byte("foreign"), 0600)
			case "missing-identity":
				raw, readErr := os.ReadFile(ownerPath)
				if readErr != nil {
					t.Fatal(readErr)
				}
				var owner WorkspaceOwner
				_ = json.Unmarshal(raw, &owner)
				owner.Preparation.Inputs[0].Identity = ""
				raw, _ = json.Marshal(owner)
				err = os.WriteFile(ownerPath, raw, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			abandonTestLease(t, lease)
			if _, err := RecoverWorkspace(lockTestContext(t), ledger); !errors.Is(err, ErrRecoveryRequired) {
				t.Fatal("discarded ambiguous evidence", err)
			}
			assertStageOriginal(t, root, "first.yaml", "old first")
			if _, err := os.Stat(ownerPath); err != nil {
				t.Fatal("recovery erased evidence", err)
			}
		})
	}
}
