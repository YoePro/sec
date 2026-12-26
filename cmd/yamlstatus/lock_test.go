package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sec/internal/governance"
)

func TestLockCLIHelpAndReadOnlyStatus(t *testing.T) {
	for _, args := range [][]string{{"help", "lock"}, {"lock", "--help"}, {"lock", "status", "-?"}} {
		var out, errOut bytes.Buffer
		if err := runCLI(args, &out, &errOut); err != nil || !strings.Contains(errOut.String(), "recover") || !strings.Contains(errOut.String(), "-write") {
			t.Fatalf("help %v: %v %s", args, err, errOut.String())
		}
	}
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"lock", "status", "-dir", dir, "-json"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	var report struct {
		Preview bool `json:"preview"`
		governance.WorkspaceLockStatus
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.State != "unlocked" || report.Preview {
		t.Fatal(report, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("status created files", err)
	}
	for _, args := range [][]string{{"lock"}, {"lock", "unknown"}, {"lock", "status", "-dir", dir, "-write"}, {"lock", "recover", "-dir", dir, "extra"}} {
		out.Reset()
		errOut.Reset()
		if err := runCLI(args, &out, &errOut); err == nil {
			t.Fatal("accepted invalid lock invocation", args)
		}
	}
}

func TestLockCLINeverStealsActiveLease(t *testing.T) {
	dir := t.TempDir()
	lease, err := governance.AcquireWorkspaceWrite(context.Background(), dir, "active-cli-test", []string{"first.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	for _, operation := range []string{"recover", "release"} {
		var out, errOut bytes.Buffer
		if err := runCLI([]string{"lock", operation, "-dir", dir, "-write"}, &out, &errOut); !errors.Is(err, governance.ErrWorkspaceActive) {
			t.Fatal("stole active lease", err)
		}
	}
}

func TestLockCLIProcessHelper(t *testing.T) {
	root := os.Getenv("SEC_YAMLSTATUS_LOCK_ROOT")
	if root == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lease, err := governance.AcquireWorkspaceWrite(ctx, filepath.Join(root, "governance"), "cli-preparation", []string{"first.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = lease.StageWorkspace(ctx, []string{"first.yaml"}, []governance.WorkspaceChange{{Path: "first.yaml", Data: []byte("new")}}, func(context.Context, governance.CandidateWorkspace) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("ready\n")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	t.Fatal("test should kill this owner")
}

func TestLockCLIRecoveryPreviewAndWrite(t *testing.T) {
	root := t.TempDir()
	ledger := filepath.Join(root, "governance")
	if err := os.Mkdir(ledger, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "first.yaml"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLockCLIProcessHelper$")
	command.Env = append(os.Environ(), "SEC_YAMLSTATUS_LOCK_ROOT="+root)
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
	if err != nil || line != "ready\n" {
		t.Fatal(line, err)
	}
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("owner was not killed")
	}
	ownerPath := filepath.Join(ledger, "yamlstatus.lock", "owner.json")
	before, err := os.ReadFile(ownerPath)
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"lock", "recover", "-dir", ledger, "-json"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Preview bool   `json:"preview"`
		Action  string `json:"action"`
	}
	if err := json.Unmarshal(out.Bytes(), &preview); err != nil || !preview.Preview || preview.Action != "abort-staging" {
		t.Fatal(preview, err)
	}
	if after, err := os.ReadFile(ownerPath); err != nil || !bytes.Equal(before, after) {
		t.Fatal("preview changed recovery evidence", err)
	}
	out.Reset()
	if err := runCLI([]string{"lock", "release", "-dir", ledger, "-write"}, &out, &errOut); !errors.Is(err, governance.ErrRecoveryRequired) {
		t.Fatal("release discarded preparation", err)
	}
	out.Reset()
	if err := runCLI([]string{"lock", "recover", "-dir", ledger, "-write", "-json"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	var result governance.WorkspaceRecoveryResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Action != "abort-staging" {
		t.Fatal(result, err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "first.yaml")); err != nil || string(data) != "original" {
		t.Fatal("recovery altered original", err)
	}
	if _, err := os.Stat(ownerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("recovery did not release ownership", err)
	}
}
