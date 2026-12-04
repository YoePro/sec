package testexec

import (
	"bytes"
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
)

// NativeProtocol identifies this hosted provider's transport, not a Sec source
// or embedded reporting ABI. stdout is reserved for one NativeResponse; normal
// diagnostic output goes to stderr. Rules: rules/tooling/testing.md §§31.5,35.4.
const NativeProtocol = "sec.test.native/1"

const nativeReportLimit = 8 << 20
const nativeDiagnosticLimit = 64 << 10

// NativeRequest is sent on the selected harness's stdin. No runner flags or
// magic environment variables become test program arguments. The harness must
// finish ordinary cleanup before reporting an invocation.
// Rules: rules/tooling/testing.md §§19–20,29,34.4,38.4–38.5.
type NativeRequest struct {
	Protocol string
	RunID    string
	PlanID   string
	Variant  string
	Tests    []Test
	FailFast bool
}

// NativeResponse carries one complete or partial structured report. Only Run
// can validate completion; successful process exit alone never passes tests.
// Rules: rules/tooling/testing.md §§30–31,35.3,37.
type NativeResponse struct {
	Protocol string
	Report   Report
}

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
	if !nativeProcessSupported || artifact.Plan.TargetOS != runtime.GOOS || artifact.Plan.TargetArch != runtime.GOARCH || artifact.Plan.Profile != "hosted" {
		return nil, fmt.Errorf("%w: native provider requires an explicitly qualified hosted artifact for %s/%s", ErrUnavailable, runtime.GOOS, runtime.GOARCH)
	}
	if !filepath.IsAbs(artifact.Path) {
		return nil, fmt.Errorf("native artifact path must be absolute")
	}
	admission, err := nativeAdmission(artifact)
	if err != nil {
		return nil, err
	}
	return &NativeProvider{admission: admission}, nil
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

// Execute launches the selected image directly (no shell), sends selected test
// metadata and collects bounded output. It reaps the process before returning;
// cancellation and residual children are cleaned up as a process group. An
// ordinary assertion failure is a completed outcome when the harness exits
// normally; nonzero exit remains a separate process fault.
// Rules: rules/tooling/testing.md §§29–31,34–38.
func (p *NativeProvider) Execute(ctx context.Context, request Request) (Report, error) {
	if err := validateRequest(request); err != nil {
		return Report{}, err
	}
	if _, err := p.Probe(ctx, request.Artifact); err != nil {
		return Report{}, err
	}
	wire := NativeRequest{NativeProtocol, request.RunID, request.Artifact.PlanID, request.Artifact.Variant, request.Artifact.Tests, request.FailFast}
	input, err := json.Marshal(wire)
	if err != nil {
		return Report{}, err
	}
	command := exec.CommandContext(ctx, request.Artifact.Path)
	command.Stdin = bytes.NewReader(input)
	stdout := &nativeOutput{limit: nativeReportLimit}
	stderr := &nativeOutput{limit: nativeDiagnosticLimit}
	command.Stdout, command.Stderr = stdout, stderr
	command.WaitDelay = time.Second
	prepareNativeProcess(command)
	startErr := command.Start()
	if startErr != nil {
		return Report{}, fmt.Errorf("start native test artifact: %w", startErr)
	}
	waitErr := command.Wait()
	cleanupNativeProcess(command)
	response := NativeResponse{}
	decoder := json.NewDecoder(bytes.NewReader(stdout.data))
	decoder.DisallowUnknownFields()
	decodeErr := decoder.Decode(&response)
	if decodeErr == nil {
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			decodeErr = fmt.Errorf("expected exactly one native report")
		}
	}
	if stdout.truncated {
		decodeErr = fmt.Errorf("native report exceeds %d bytes", nativeReportLimit)
	}
	if decodeErr == nil && response.Protocol != NativeProtocol {
		decodeErr = fmt.Errorf("unsupported native report protocol %q", response.Protocol)
	}
	// A process fault takes precedence over incomplete transport; retain any
	// decodable observations without fabricating an active-test attribution.
	if waitErr != nil {
		if decodeErr != nil && response.Report.RunID == "" && response.Report.PlanID == "" {
			response.Report.RunID, response.Report.PlanID = request.RunID, request.Artifact.PlanID
		}
		response.Report.Faults = append(response.Report.Faults, Fault{Kind: Crash, Recovery: Restart, Message: fmt.Sprintf("native test process: %v; stderr: %s", waitErr, stderr.data)})
		return response.Report, nil
	}
	if decodeErr != nil {
		response.Report.Faults = append(response.Report.Faults, Fault{Kind: InvalidReport, Recovery: CannotContinue, Message: fmt.Sprintf("native report: %v; stderr: %s", decodeErr, stderr.data)})
	}
	return response.Report, nil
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
