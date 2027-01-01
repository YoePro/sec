package testexec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"sec/internal/layout"
)

// NativeProtocol identifies this hosted provider's transport, not a Sec source
// or embedded reporting ABI: the compiler-generated static harness writes
// fixed 16-byte event records (events.go) to file descriptor 3, and the host
// maps their compact TestId/AssertionId back to the artifact's metadata. The
// test program's own stdin is empty and its stdout/stderr stay its own.
// Rules: rules/tooling/testing.md §§31.5,35.4,36.
const NativeProtocol = "sec.test.native-events/1"

// nativeEventChannel is the child's file descriptor of the event channel;
// nativeGateChannel is the fail-fast gate: the harness reads one byte from it
// before each test and stops scheduling tests at end of file. Without
// fail-fast the gate is not opened and every selected test runs.
const (
	nativeEventChannel = 3
	nativeGateChannel  = 4
)

const nativeOutputLimit = 64 << 10

// NativeProvider executes one explicitly admitted hosted artifact on Linux.
// Admission must come from the caller's resolved executable-target policy:
// matching OS/architecture is a necessary guard, never ABI qualification. It
// never discovers artifacts, compiles source, selects a host plan or retries.
// Rules: rules/tooling/testing.md §§34.2,35,37.6.
type NativeProvider struct{ admission string }

// NewNativeProvider binds the provider to the exact caller-qualified artifact,
// selected plan and Sema test metadata. This is explicit native-provider setup,
// not automatic compatibility inference. Unsupported hosts remain unavailable.
// Rules: rules/tooling/testing.md §§26.4,34.2,35.2–35.3.
func NewNativeProvider(artifact Artifact) (*NativeProvider, error) {
	if err := validateRequest(Request{RunID: "native-admission", Artifact: artifact}); err != nil {
		return nil, err
	}
	if err := NativePlanAvailability(artifact.Plan); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(artifact.Path) {
		return nil, fmt.Errorf("native artifact path must be absolute")
	}
	ids := map[uint32]bool{}
	for _, test := range artifact.Tests {
		if test.ID == 0 || ids[test.ID] {
			return nil, fmt.Errorf("native artifact requires unique compact TestIds")
		}
		ids[test.ID] = true
	}
	admission, err := nativeAdmission(artifact)
	if err != nil {
		return nil, err
	}
	return &NativeProvider{admission: admission}, nil
}

// NativePlanAvailability checks this provider's process/target prerequisites.
// It is shared by CLI execution and editor action availability, and never
// establishes artifact ABI qualification or substitutes the host's plan.
// Rules: rules/tooling/testing.md §§26.4,34.2,35.2-35.3.
func NativePlanAvailability(plan layout.ResolvedScalarPlan) error {
	if !nativeProcessSupported || plan.TargetOS != runtime.GOOS || plan.TargetArch != runtime.GOARCH || plan.Profile != "hosted" {
		return fmt.Errorf("%w: no native execution provider for target %s-%s profile %s on %s/%s", ErrUnavailable, plan.TargetOS, plan.TargetArch, plan.Profile, runtime.GOOS, runtime.GOARCH)
	}
	return nil
}

// nativeAdmission snapshots resolved meaning and test metadata without retaining
// caller-owned slices or capability maps. Plan identity uses the canonical key.
// Rules: rules/tooling/testing.md §§26.4,34.2; rules/platform/platform_model.md §23.
func nativeAdmission(artifact Artifact) (string, error) {
	value := struct {
		Path, PlanID, Variant, Plan string
		Tests                       []Test
	}{
		artifact.Path, artifact.PlanID, artifact.Variant, artifact.Plan.Fingerprints().Plan, artifact.Tests,
	}
	data, err := json.Marshal(value)
	return string(data), err
}

// Probe checks this exact admitted artifact without launching it. Debug/reset/
// interrupt controls are not advertised by this provider.
// Rules: rules/tooling/testing.md §§35.1–35.3.
func (p *NativeProvider) Probe(ctx context.Context, artifact Artifact) (Capabilities, error) {
	if ctx == nil {
		return Capabilities{}, fmt.Errorf("native probe requires a context")
	}
	if err := ctx.Err(); err != nil {
		return Capabilities{}, err
	}
	if err := validateRequest(Request{RunID: "native-probe", Artifact: artifact}); err != nil {
		return Capabilities{}, err
	}
	admission, err := nativeAdmission(artifact)
	if err != nil {
		return Capabilities{}, err
	}
	if p == nil || p.admission != admission {
		return Capabilities{}, ErrUnavailable
	}
	info, err := os.Stat(artifact.Path)
	if err != nil {
		return Capabilities{}, fmt.Errorf("%w: native artifact: %v", ErrUnavailable, err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return Capabilities{}, ErrUnavailable
	}
	return Capabilities{Execute: true}, nil
}

// Execute launches the selected image directly (no shell) with the event
// channel on file descriptor 3, decodes the events while the harness runs and
// reaps the process before returning; cancellation and residual children are
// cleaned up as a process group. Fail-fast closes the gate after the first
// failed test, so no further test starts and no running test is interrupted
// (testing.md § 29.2). An ordinary assertion failure is a completed outcome when the
// harness completes the run; a nonzero exit or a cut stream is a fault,
// attributed to the started, unfinished test when there is one.
// Rules: rules/tooling/testing.md §§29–31,34–38.
func (p *NativeProvider) Execute(ctx context.Context, request Request) (Report, error) {
	if err := validateRequest(request); err != nil {
		return Report{}, err
	}
	if _, err := p.Probe(ctx, request.Artifact); err != nil {
		return Report{}, err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return Report{}, err
	}
	defer reader.Close()
	command := exec.CommandContext(ctx, request.Artifact.Path)
	stdout := &nativeOutput{limit: nativeOutputLimit}
	stderr := &nativeOutput{limit: nativeOutputLimit}
	command.Stdout, command.Stderr = stdout, stderr
	command.ExtraFiles = []*os.File{writer}
	var gate *os.File
	if request.FailFast {
		gateReader, gateWriter, err := os.Pipe()
		if err != nil {
			writer.Close()
			return Report{}, err
		}
		defer gateReader.Close()
		gate = gateWriter
		defer func() {
			if gate != nil {
				gate.Close()
			}
		}()
		command.ExtraFiles = append(command.ExtraFiles, gateReader)
		// The first test may start.
		if _, err := gate.Write([]byte{1}); err != nil {
			writer.Close()
			return Report{}, err
		}
	}
	command.WaitDelay = time.Second
	prepareNativeProcess(command)
	startErr := command.Start()
	writer.Close()
	if startErr != nil {
		return Report{}, fmt.Errorf("start native test artifact: %w", startErr)
	}
	collector := newEventCollector(request)
	var streamErr error
	record := make([]byte, EventRecordSize)
	for {
		count, err := io.ReadFull(reader, record)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			streamErr = fmt.Errorf("event channel cut after a partial record (%d bytes)", count)
			break
		}
		events, err := DecodeEvents(record)
		if err == nil {
			var stop bool
			stop, err = collector.accept(events[0])
			switch {
			case stop:
				// Fail-fast: close the gate so the harness schedules no
				// further test; the running test was already finished.
				gate.Close()
				gate = nil
			case err == nil && gate != nil && events[0].Kind == EventTestFinished:
				_, _ = gate.Write([]byte{1})
			}
		}
		if err != nil {
			streamErr = err
			_ = command.Cancel()
			break
		}
	}
	waitErr := command.Wait()
	cleanupNativeProcess(command)
	report := collector.finalReport()
	output := func() string {
		return fmt.Sprintf("stdout: %s; stderr: %s", stdout.data, stderr.data)
	}
	switch {
	case streamErr != nil:
		report.Faults = append(report.Faults, Fault{Kind: InvalidReport, Active: collector.activeIdentity(), Recovery: CannotContinue, Message: fmt.Sprintf("native test events: %v; %s", streamErr, output())})
	case waitErr != nil:
		report.Faults = append(report.Faults, Fault{Kind: Crash, Active: collector.activeIdentity(), Recovery: Restart, Message: fmt.Sprintf("native test process: %v; %s", waitErr, output())})
	case !collector.complete():
		report.Faults = append(report.Faults, Fault{Kind: InvalidReport, Active: collector.activeIdentity(), Recovery: CannotContinue, Message: fmt.Sprintf("native test events ended before RunFinished; %s", output())})
	}
	if len(report.Faults) != 0 && !collector.complete() {
		report.NotRun = collector.unstarted()
	}
	return report, nil
}

// nativeOutput drains process pipes while bounding retained reporting data.
// Rules: rules/tooling/testing.md §§31.5,35.4,37.4.
type nativeOutput struct {
	data      []byte
	limit     int
	truncated bool
}

// Write retains only the configured prefix without blocking a noisy child on
// an undrained pipe. Truncated structured results never count as completed.
// Rules: rules/tooling/testing.md §§31.5,35.4,37.
func (w *nativeOutput) Write(data []byte) (int, error) {
	size := len(data)
	remaining := w.limit - len(w.data)
	if size > remaining {
		w.truncated = true
		data = data[:remaining]
	}
	w.data = append(w.data, data...)
	return size, nil
}
