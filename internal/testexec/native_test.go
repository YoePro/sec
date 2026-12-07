package testexec

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
	"strconv"
	"testing"
	"time"
)

// TestNativeProvider exercises a real executable through the provider and the
// shared report validator; the executable implements only the native transport.
// Rules: rules/tooling/testing.md §§29–31,34–38,43.7.
func TestNativeProvider(t *testing.T) {
	if !nativeProcessSupported {
		t.Skip("native process cleanup is not implemented on this host")
	}
	definition, ok := platformtarget.Find(platformtarget.Host())
	if !ok {
		t.Fatal("host target missing from canonical registry")
	}
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	binary := filepath.Join(directory, "helper")
	command := exec.Command("go", "build", "-trimpath", "-o", binary, "./testdata/native-helper")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build helper: %v\n%s", err, output)
	}
	image, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"passed", "failed", "skipped", "failfast", "unexpected", "noisy", "count-mismatch", "unknown-test", "unknown-assertion", "missing", "empty", "malformed", "crash", "partial-crash", "late-crash", "timeout", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			request := nativeRequest(t)
			request.Artifact.Path = filepath.Join(directory, mode)
			request.Artifact.Plan = plan
			request.Artifact.Variant = "native-debug"
			marker := request.Artifact.Path + ".pid"
			if err := os.WriteFile(request.Artifact.Path, image, 0700); err != nil {
				t.Fatal(err)
			}
			provider, err := NewNativeProvider(request.Artifact)
			if err != nil {
				t.Fatal(err)
			}
			// Metadata admitted by the provider is detached from mutable caller storage.
			original := request.Artifact.Tests[0].Identity.Path[0]
			request.Artifact.Tests[0].Identity.Path[0] = "changed"
			if capabilities, err := provider.Probe(context.Background(), request.Artifact); !errors.Is(err, ErrUnavailable) || capabilities.Execute {
				t.Fatalf("changed selection admitted: %+v %v", capabilities, err)
			}
			request.Artifact.Tests[0].Identity.Path[0] = original
			if capabilities, err := provider.Probe(context.Background(), request.Artifact); err != nil || !capabilities.Execute || capabilities.Debug || capabilities.Reset || capabilities.Interrupt {
				t.Fatalf("probe: %+v %v", capabilities, err)
			}
			request.FailFast = mode == "failfast"
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var result Execution
			if mode == "timeout" || mode == "cancel" {
				// Wait until both launcher and child are running, then interrupt the run.
				runCtx, stop := context.WithCancel(ctx)
				results := make(chan Execution, 1)
				go func() { results <- Run(runCtx, provider, request) }()
				var pid int
				deadline := time.After(5 * time.Second)
				ticker := time.NewTicker(5 * time.Millisecond)
				defer ticker.Stop()
			waitChild:
				for {
					select {
					case <-deadline:
						stop()
						<-results
						t.Fatal("child did not start")
					case <-ticker.C:
						data, err := os.ReadFile(marker)
						if err == nil {
							pid, _ = strconv.Atoi(string(data))
							if pid > 0 {
								break waitChild
							}
						}
					}
				}
				if mode == "timeout" {
					// A separately exercised runner deadline must also clean process groups.
					stop()
					<-results
					assertNativeChildStopped(t, pid)
					_ = os.Remove(marker)
					request.Timeout = 500 * time.Millisecond
					result = Run(ctx, provider, request)
					data, _ := os.ReadFile(marker)
					pid, _ = strconv.Atoi(string(data))
				} else {
					stop()
					result = <-results
				}
				if result.Status != ExecutionFailed {
					t.Fatal(result)
				}
				expected := Cancelled
				if mode == "timeout" {
					expected = Timeout
				}
				found := false
				for _, fault := range result.Report.Faults {
					if fault.Kind == expected {
						found = true
					}
				}
				if !found {
					t.Fatalf("missing %s: %+v", expected, result)
				}
				assertNativeChildStopped(t, pid)
				return
			}
			result = Run(ctx, provider, request)
			switch mode {
			case "passed", "failed", "skipped", "failfast", "unexpected", "noisy":
				if result.Status != Completed || result.Err != nil {
					t.Fatalf("%+v", result)
				}
				expected := Passed
				if mode == "failed" || mode == "failfast" || mode == "unexpected" {
					expected = Failed
				}
				if mode == "skipped" {
					expected = Skipped
				}
				first := result.Report.Invocations[0]
				if first.Outcome != expected || first.Identity.Path[0] != request.Artifact.Tests[0].Identity.Path[0] {
					t.Fatal(result)
				}
				switch mode {
				case "failfast":
					if len(result.Report.Invocations) != 1 || len(result.Report.NotRun) != 1 {
						t.Fatal(result)
					}
				case "failed":
					if len(first.Failures) != 1 || first.Failures[0].Kind != "expect-failed" || first.Failures[0].Message != "first" || first.Failures[0].Source.Line != 11 ||
						len(first.Logs) != 1 || first.Logs[0] != "note" || result.Report.Invocations[1].Outcome != Passed {
						t.Fatalf("failure records: %+v", result.Report)
					}
				case "skipped":
					if first.Message != "later" {
						t.Fatalf("skip message: %+v", first)
					}
				case "unexpected":
					second := result.Report.Invocations[1]
					if first.Failures[0].UnexpectedError != "E.Broken" || second.Failures[0].UnexpectedError != "E (error identity 2)" {
						t.Fatalf("unexpected errors: %+v", result.Report)
					}
				}
			default:
				if result.Status != ExecutionFailed {
					t.Fatalf("false completion: %+v", result)
				}
				if mode == "crash" && (len(result.Report.Faults) == 0 || result.Report.Faults[0].Kind != Crash) {
					t.Fatalf("process crash was not classified: %+v", result)
				}
				if mode == "partial-crash" || mode == "late-crash" {
					var crash *Fault
					for index := range result.Report.Faults {
						if result.Report.Faults[index].Kind == Crash {
							crash = &result.Report.Faults[index]
						}
					}
					if crash == nil {
						t.Fatalf("process crash was not classified: %+v", result)
					}
					// The crash is attributed to the started, unfinished test only.
					if mode == "partial-crash" && (len(result.Report.Invocations) != 1 || crash.Active == nil || crash.Active.Path[0] != request.Artifact.Tests[1].Identity.Path[0]) {
						t.Fatalf("partial crash evidence: %+v", result.Report)
					}
					if mode == "late-crash" && (len(result.Report.Invocations) != 2 || crash.Active != nil) {
						t.Fatalf("late crash evidence: %+v", result.Report)
					}
				}
			}
			changedFacts := request
			changedFacts.Artifact.Plan.ABI = "other-abi"
			if capabilities, err := provider.Probe(ctx, changedFacts.Artifact); !errors.Is(err, ErrUnavailable) || capabilities.Execute {
				t.Fatalf("changed plan facts admitted: %+v %v", capabilities, err)
			}
			changed := request
			changed.Artifact.PlanID = "other"
			if got := Run(ctx, provider, changed); got.Status != Unavailable {
				t.Fatalf("foreign plan launched: %+v", got)
			}
			if err := os.Remove(request.Artifact.Path); err != nil {
				t.Fatal(err)
			}
			if got := Run(ctx, provider, request); got.Status != Unavailable {
				t.Fatalf("missing image: %+v", got)
			}
		})
	}

	t.Run("launch-failure", func(t *testing.T) {
		request := nativeRequest(t)
		request.Artifact.Path = filepath.Join(directory, "invalid-image")
		request.Artifact.Plan = plan
		if err := os.WriteFile(request.Artifact.Path, []byte("invalid native image"), 0700); err != nil {
			t.Fatal(err)
		}
		provider, err := NewNativeProvider(request.Artifact)
		if err != nil {
			t.Fatal(err)
		}
		if result := Run(context.Background(), provider, request); result.Status != ExecutionFailed || result.Err == nil {
			t.Fatalf("launch failure: %+v", result)
		}
		if err := os.Chmod(request.Artifact.Path, 0600); err != nil {
			t.Fatal(err)
		}
		if result := Run(context.Background(), provider, request); result.Status != Unavailable {
			t.Fatalf("non-executable artifact: %+v", result)
		}
	})
	request := providerRequest(t, 32)
	request.Artifact.Path = binary
	if _, err := NewNativeProvider(request.Artifact); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("foreign target accepted: %v", err)
	}
	unnumbered := nativeRequest(t)
	unnumbered.Artifact.Path, unnumbered.Artifact.Plan = binary, plan
	unnumbered.Artifact.Tests[1].ID = 1
	if _, err := NewNativeProvider(unnumbered.Artifact); err == nil {
		t.Fatal("duplicate compact TestId admitted")
	}
}

// nativeRequest is the provider request with the compact TestIds and the
// host-side assertion metadata of the hosted event transport.
func nativeRequest(t *testing.T) Request {
	t.Helper()
	request := providerRequest(t, 64)
	for index := range request.Artifact.Tests {
		test := &request.Artifact.Tests[index]
		test.ID = uint32(index + 1)
		test.Assertions = []Assertion{
			{ID: 1, Kind: "expect-failed", Message: "first", Source: sema.TestSourceLocation{File: test.Source.File, Line: 11, Column: 5}},
			{ID: 2, Kind: "skip", Message: "later"},
			{ID: 3, Kind: "log", Message: "note"},
			{ID: 4, Kind: "unexpected-error", ErrorType: "E", ErrorValues: map[uint32]string{1: "E.Broken"}},
		}
	}
	return request
}
