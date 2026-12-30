// Package linking owns native linker-boundary outcomes, not source semantics or
// a second compilation track. link_plan.go builds the canonical LinkPlan.
package linking

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"sec/internal/diagnostics"
)

type FailureClass string

const (
	ToolchainInvocationFailure  FailureClass = "ToolchainInvocationFailure"
	LinkResolutionFailure       FailureClass = "LinkResolutionFailure"
	ArtifactVerificationFailure FailureClass = "ArtifactVerificationFailure"
)

// Failure carries producer-classified build failure evidence. No source span or
// semantic proof state is inferred from a linker message.
// Rules: rules/compiler/linking.md §64; rules/tooling/diagnostics.md §§8-10,14.
type Failure struct {
	Class                        FailureClass
	Tool, Target, Output, Detail string
	Cause                        error
}

func (f *Failure) Error() string {
	message := string(f.Class) + ": " + f.Tool
	if f.Detail != "" {
		message += ": " + strings.TrimSpace(f.Detail)
	}
	if f.Cause != nil {
		message += ": " + f.Cause.Error()
	}
	return message
}
func (f *Failure) Unwrap() error { return f.Cause }
func (f *Failure) DiagnosticID() string {
	switch f.Class {
	case ToolchainInvocationFailure:
		return diagnostics.LinkToolchainInvocation
	case LinkResolutionFailure:
		return diagnostics.LinkResolution
	case ArtifactVerificationFailure:
		return diagnostics.LinkArtifactVerification
	}
	return ""
}

type DriverRequest struct {
	Tool, Target, Output string
	Arguments            []string
	Stdout, Stderr       io.Writer
	// ResponseFile is an explicit selected-toolchain transport contract. Zero
	// keeps direct argv; neither the executable name nor host chooses a style.
	ResponseFile ResponseFileStyle
	// WorkingDirectory is absolute when supplied; empty snapshots the caller's
	// cwd during preparation. Environment nil snapshots the caller's complete
	// environment; a nonnil empty slice explicitly clears it. An explicit cwd
	// or environment requires an absolute Tool, avoiding ambient PATH lookup.
	WorkingDirectory string
	Environment      []string
	// Reproducibility is an optional explicit selected-toolchain contract, never
	// inferred from Tool/Target spelling. LinkEnvironment must match that
	// contract's scope; preparation freezes the effective mode.
	LinkEnvironment string
	Reproducibility *LinkReproducibilityPolicy
	// Verify checks the candidate against its link plan before publication; an
	// error keeps the previous output.
	Verify func(candidate string) error
}

// RunDriver classifies by the failing operation, never by stderr keywords.
// Missing/start/crash/cancellation failures are invocation failures; a normally
// exited unsuccessful driver is a resolution failure. A successful driver must
// produce a fresh nonempty regular candidate before atomic publication. A link
// plan adds its own artifact verification through Verify.
// Preparation freezes execution state and any explicit reproducibility policy.
// Rules: rules/compiler/linking.md §§50-51,60-61,64; rules/compiler/compiler_pipeline.md §§32-34.
func RunDriver(ctx context.Context, request DriverRequest) error {
	invocation, err := PrepareDriverInvocation(request)
	if err != nil {
		return err
	}
	return RunPreparedDriver(ctx, invocation)
}

// RunPreparedDriver executes only the frozen invocation, without re-reading
// cwd, PATH or the parent environment. Staging and publication use absolute
// output paths; direct/response transport shares the same execution facts.
// Rules: rules/compiler/linking.md §§50-51,58,60,64.
func RunPreparedDriver(ctx context.Context, invocation DriverInvocation) error {
	request := invocation.request
	fail := func(class FailureClass, detail string, cause error) error {
		return &Failure{class, request.Tool, request.Target, request.Output, detail, cause}
	}
	if !invocation.issued {
		return fail(ToolchainInvocationFailure, "linker invocation has not been prepared", nil)
	}
	facts := invocation.facts
	staged, err := os.CreateTemp(filepath.Dir(facts.Output), ".sec-link-*"+filepath.Ext(facts.Output))
	if err != nil {
		return fail(ToolchainInvocationFailure, "cannot stage linker output", err)
	}
	candidate := staged.Name()
	defer os.Remove(candidate)
	if err := staged.Close(); err != nil {
		return fail(ToolchainInvocationFailure, "cannot close staged output", err)
	}
	if err := os.Remove(candidate); err != nil {
		return fail(ToolchainInvocationFailure, "cannot prepare fresh output", err)
	}
	args := append(append([]string{}, facts.Arguments...), "-o", candidate)
	args, cleanup, err := prepareDriverArguments(args, facts.ResponseFile, filepath.Dir(candidate))
	if err != nil {
		return fail(ToolchainInvocationFailure, "cannot prepare linker argument transport", err)
	}
	defer cleanup()
	command := exec.CommandContext(ctx, facts.Tool, args...)
	command.Dir = facts.WorkingDirectory
	command.Env = append([]string{}, facts.Environment...)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err = command.Run()
	output := stdout.String() + stderr.String()
	if err != nil {
		if ctx.Err() != nil {
			return fail(ToolchainInvocationFailure, output, ctx.Err())
		}
		if exit, ok := err.(*exec.ExitError); ok && exit.ProcessState.Exited() {
			return fail(LinkResolutionFailure, output, err)
		}
		return fail(ToolchainInvocationFailure, output, err)
	}
	info, err := os.Lstat(candidate)
	if err != nil {
		return fail(ArtifactVerificationFailure, "linker succeeded without a readable output artifact", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fail(ArtifactVerificationFailure, "linker output must be a nonempty regular file", nil)
	}
	if request.Verify != nil {
		if err := request.Verify(candidate); err != nil {
			return fail(ArtifactVerificationFailure, "the linked image does not satisfy its link plan", err)
		}
	}
	if err := os.Rename(candidate, facts.Output); err != nil {
		return fail(ArtifactVerificationFailure, "cannot publish verified candidate", err)
	}
	if request.Stdout != nil {
		_, _ = request.Stdout.Write(stdout.Bytes())
	}
	if request.Stderr != nil {
		_, _ = request.Stderr.Write(stderr.Bytes())
	}
	return nil
}

// Help names the next action without guessing a source-code correction.
// Rules: rules/compiler/linking.md §64; rules/tooling/diagnostics.md §3(6).
func (f *Failure) Help() string {
	switch f.Class {
	case ToolchainInvocationFailure:
		return "Check the selected linker driver, its executable permissions, toolchain availability and invocation resources."
	case LinkResolutionFailure:
		return "Inspect the linker output and the selected symbols, dependencies, libraries and target options."
	case ArtifactVerificationFailure:
		return "The linker reported success but its candidate could not be accepted. Check the output artifact and destination; the previous output was preserved."
	}
	return fmt.Sprintf("Inspect the %s build failure.", f.Class)
}
