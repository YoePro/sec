package testsupport

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// CheckVerifierRejection requires a normal diagnostic failure (exit 1) and the
// expected invariant on a stderr error line. Crashes, timeouts, launch failures,
// stdout text, successful acceptance and unrelated failures are not rejection
// evidence. The caller supplies its context/deadline and exact tool/arguments;
// this helper never invokes a shell or selects/rebuilds a target.
// Rules: rules/compiler/compiler_testing.md §§8,22,43,53–54.
func CheckVerifierRejection(ctx context.Context, tool string, arguments []string, invariant string) error {
	if invariant == "" || strings.ContainsAny(invariant, "\r\n") {
		return fmt.Errorf("verifier rejection requires one non-empty invariant line")
	}
	output, err := runVerifier(ctx, tool, arguments)
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != 1 {
		return fmt.Errorf("expected verifier diagnostic exit 1, got %v; stderr: %s", err, output)
	}
	for _, line := range strings.Split(string(output), "\n") {
		marker := strings.Index(line, "error:")
		if marker >= 0 && strings.Contains(line[marker+len("error:"):], invariant) {
			return nil
		}
	}
	return fmt.Errorf("verifier did not diagnose invariant %q; stderr: %s", invariant, output)
}

// CheckVerifierAcceptance proves the companion valid input is accepted by the
// same tool. An always-rejecting tool cannot certify a negative corpus.
// Rules: rules/compiler/compiler_testing.md §§7,22,53–54.
func CheckVerifierAcceptance(ctx context.Context, tool string, arguments []string) error {
	output, err := runVerifier(ctx, tool, arguments)
	if err != nil || strings.Contains(string(output), "error:") {
		return fmt.Errorf("valid verifier control rejected: %v; stderr: %s", err, output)
	}
	return nil
}

// runVerifier bounds runtime and retained diagnostics without interpreting a
// crash or internal fault as an ordinary compiler rejection.
// Rules: rules/compiler/compiler_testing.md §§8,22,43,53–54.
func runVerifier(ctx context.Context, tool string, arguments []string) ([]byte, error) {
	if ctx == nil {
		return nil, fmt.Errorf("verifier requires a context")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if _, bounded := ctx.Deadline(); !bounded {
		return nil, fmt.Errorf("verifier requires an explicit deadline")
	}
	stderr := &verifierOutput{}
	command := exec.CommandContext(ctx, tool, arguments...)
	command.Stderr = stderr
	command.WaitDelay = time.Second
	err := command.Run()
	if ctx.Err() != nil {
		return stderr.data, fmt.Errorf("verifier did not complete: %w", ctx.Err())
	}
	if stderr.truncated {
		return stderr.data, fmt.Errorf("verifier diagnostic exceeded output limit")
	}
	for _, marker := range []string{"LLVM ERROR:", "PLEASE submit a bug report", "Stack dump:", "fatal error:", "panic:"} {
		if strings.Contains(string(stderr.data), marker) {
			return stderr.data, fmt.Errorf("verifier reported an internal fault")
		}
	}
	return stderr.data, err
}

// verifierOutput drains stderr while bounding retained failure artifacts.
// Rules: rules/compiler/compiler_testing.md §§43,53.
type verifierOutput struct {
	data      []byte
	truncated bool
}

// Write retains at most 64 KiB; truncation invalidates the rejection evidence.
// Rules: rules/compiler/compiler_testing.md §§22,43,53.
func (output *verifierOutput) Write(data []byte) (int, error) {
	size := len(data)
	remaining := (64 << 10) - len(output.data)
	if len(data) > remaining {
		data = data[:remaining]
		output.truncated = true
	}
	output.data = append(output.data, data...)
	return size, nil
}
