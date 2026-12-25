//go:build linux

package testsupport

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// TestMutationWaitingProcess provides a synchronized nonterminating worker,
// never a wall-clock sleep used to coordinate the assertion in its parent.
// Rules: rules/compiler/compiler_testing.md sections 43,53.
func TestMutationWaitingProcess(t *testing.T) {
	if os.Getenv("SEC_MUTATION_WAIT_HELPER") == "1" {
		fmt.Println("ready")
		<-time.NewTimer(time.Hour).C
	}
}

// TestMutationProcessCancellation waits for a real worker handshake, verifies
// its isolated process group, then cancels and reaps it. A timeout/cancellation
// must not leave the observer running or masquerade as semantic detection.
// Rules: rules/compiler/compiler_testing.md sections 37-38,43,53.
func TestMutationProcessCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMutationWaitingProcess$")
	cmd.Env = append(os.Environ(), "SEC_MUTATION_WAIT_HELPER=1")
	configureMutationProcess(cmd)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	line, err := bufio.NewReader(pipe).ReadString('\n')
	if err != nil || line != "ready\n" {
		t.Fatal("worker did not start", line, err)
	}
	group, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil || group != cmd.Process.Pid {
		t.Fatal("worker did not receive an isolated process group", group, err)
	}
	cancel()
	err = cmd.Wait()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ProcessState.Exited() || ctx.Err() != context.Canceled {
		t.Fatal("worker cancellation did not kill and reap it", err, ctx.Err())
	}
}
