package governance

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestWorkspaceLockProcessHelper runs only in a disposable subprocess. A pipe
// handshake confirms actual kernel ownership before the parent probes or kills
// it; elapsed sleeps are not used to infer that a child acquired a lock.
func TestWorkspaceLockProcessHelper(t *testing.T) {
	mode := os.Getenv("SEC_GOVERNANCE_LOCK_HELPER")
	if mode == "" {
		return
	}
	dir := os.Getenv("SEC_GOVERNANCE_LOCK_TEST_DIR")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var lease *WorkspaceLease
	var err error
	if mode == "reader" {
		lease, err = AcquireWorkspaceRead(ctx, dir)
	} else {
		lease, err = AcquireWorkspaceWrite(ctx, dir, "subprocess-test", []string{"first.yaml", "second.yaml"})
	}
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("ready")
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

type workspaceLockChild struct {
	command *exec.Cmd
	input   io.WriteCloser
}

func startWorkspaceLockChild(t *testing.T, dir, mode string) *workspaceLockChild {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkspaceLockProcessHelper$")
	command.Env = append(os.Environ(), "SEC_GOVERNANCE_LOCK_HELPER="+mode, "SEC_GOVERNANCE_LOCK_TEST_DIR="+dir)
	command.Stderr = os.Stderr
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = command.Process.Kill() })
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || line != "ready\n" {
		t.Fatalf("child failed before owning lock: %q %v", line, err)
	}
	return &workspaceLockChild{command: command, input: input}
}

func (child *workspaceLockChild) release(t *testing.T) {
	t.Helper()
	if _, err := io.WriteString(child.input, "release\n"); err != nil {
		t.Fatal(err)
	}
	if err := child.command.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceKernelLocksAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	child := startWorkspaceLockChild(t, dir, "reader")
	reader, err := AcquireWorkspaceRead(lockTestContext(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	expectLockBlocked(t, func(ctx context.Context) (*WorkspaceLease, error) {
		return AcquireWorkspaceWrite(ctx, dir, "test", nil)
	})
	child.release(t)
	// The parent's remaining reader still excludes a writer.
	expectLockBlocked(t, func(ctx context.Context) (*WorkspaceLease, error) {
		return AcquireWorkspaceWrite(ctx, dir, "test", nil)
	})
	closeTestLease(t, reader)
	child = startWorkspaceLockChild(t, dir, "writer")
	expectLockBlocked(t, func(ctx context.Context) (*WorkspaceLease, error) { return AcquireWorkspaceRead(ctx, dir) })
	expectLockBlocked(t, func(ctx context.Context) (*WorkspaceLease, error) {
		return AcquireWorkspaceWrite(ctx, dir, "test", nil)
	})
	child.release(t)
	writer, err := AcquireWorkspaceWrite(lockTestContext(t), dir, "after-child", nil)
	if err != nil {
		t.Fatal(err)
	}
	closeTestLease(t, writer)
}

// TestWorkspaceKilledWriterRetainsEvidence proves kernel unlock on process
// death is insufficient permission to observe or modify the data. A killed
// shared reader, which never began mutation, leaves no owner to recover.
func TestWorkspaceKilledOwner(t *testing.T) {
	for _, mode := range []string{"reader", "writer"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			dataPath := filepath.Join(dir, "first.yaml")
			if err := os.WriteFile(dataPath, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			child := startWorkspaceLockChild(t, dir, mode)
			ownerPath := filepath.Join(dir, workspaceLockName, "owner.json")
			before, readErr := os.ReadFile(ownerPath)
			if mode == "writer" && readErr != nil {
				t.Fatal(readErr)
			}
			if err := child.command.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := child.command.Wait(); err == nil {
				t.Fatal("child unexpectedly exited successfully")
			}
			reader, err := AcquireWorkspaceRead(lockTestContext(t), dir)
			if mode == "reader" {
				if err != nil {
					t.Fatal(err)
				}
				closeTestLease(t, reader)
				return
			}
			if reader != nil || !errors.Is(err, ErrRecoveryRequired) {
				t.Fatalf("read abandoned workspace: %v", err)
			}
			if writer, err := AcquireWorkspaceWrite(lockTestContext(t), dir, "after-crash", nil); writer != nil || !errors.Is(err, ErrRecoveryRequired) {
				t.Fatalf("overwrote abandoned owner: %v", err)
			}
			after, err := os.ReadFile(ownerPath)
			if err != nil || string(after) != string(before) {
				t.Fatal("crash recovery evidence was changed")
			}
			if data, err := os.ReadFile(dataPath); err != nil || string(data) != "original" {
				t.Fatal("lock acquisition touched original data")
			}
		})
	}
}
