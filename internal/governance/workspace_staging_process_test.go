package governance

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspaceStagingProcessHelper(t *testing.T) {
	root := os.Getenv("SEC_GOVERNANCE_STAGE_TEST_ROOT")
	if root == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lease, err := AcquireWorkspaceWrite(ctx, filepath.Join(root, "governance"), "prepare-test", []string{"first.yaml", "new.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lease.StageWorkspace(ctx, []string{"first.yaml", "stable.yaml", "new.yaml"},
		[]WorkspaceChange{{Path: "first.yaml", Data: []byte("new first")}, {Path: "new.yaml", Data: []byte("new file")}},
		func(context.Context, CandidateWorkspace) error { return nil }); err != nil {
		t.Fatal(err)
	}
	fmt.Println("prepared")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	t.Fatal("helper should be killed while its preparation is live")
}

// TestWorkspaceKilledPreparation checks the durable manifest against physical
// siblings after actual process death. No original or backup rename occurred;
// the reader must refuse rather than infer that OS unlock means completion.
func TestWorkspaceKilledPreparation(t *testing.T) {
	root := t.TempDir()
	ledger := filepath.Join(root, "governance")
	if err := os.Mkdir(ledger, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first.yaml", "stable.yaml"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkspaceStagingProcessHelper$")
	command.Env = append(os.Environ(), "SEC_GOVERNANCE_STAGE_TEST_ROOT="+root)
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
	if err != nil || line != "prepared\n" {
		t.Fatalf("child failed before preparation: %q %v", line, err)
	}
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("expected killed process")
	}
	raw, err := os.ReadFile(filepath.Join(ledger, workspaceLockName, "owner.json"))
	if err != nil {
		t.Fatal(err)
	}
	var owner WorkspaceOwner
	if err := json.Unmarshal(raw, &owner); err != nil || owner.Phase != "prepared" || owner.Preparation == nil || len(owner.Preparation.Inputs) != 3 || len(owner.Preparation.Files) != 2 {
		t.Fatalf("incomplete durable preparation: %+v %v", owner, err)
	}
	for _, file := range owner.Preparation.Files {
		if _, err := os.Stat(filepath.Join(root, file.Temporary)); err != nil {
			t.Fatal("lost recorded staging output", err)
		}
		if _, err := os.Stat(filepath.Join(root, file.Backup)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("created backup during preparation")
		}
	}
	assertStageOriginal(t, root, "first.yaml", "original")
	assertStageOriginal(t, root, "stable.yaml", "original")
	if _, err := os.Stat(filepath.Join(root, "new.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("published new file")
	}
	if reader, err := AcquireWorkspaceRead(lockTestContext(t), ledger); reader != nil || !errors.Is(err, ErrRecoveryRequired) {
		t.Fatal("read abandoned prepared workspace", err)
	}
	result, err := RecoverWorkspace(lockTestContext(t), ledger)
	if err != nil || result.Action != "abort-staging" {
		t.Fatal("could not abort killed preparation", result, err)
	}
	assertStageOriginal(t, root, "first.yaml", "original")
	for _, file := range owner.Preparation.Files {
		if _, err := os.Stat(filepath.Join(root, file.Temporary)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("owned temporary remains after recovery", err)
		}
	}
}
