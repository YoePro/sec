package testsupport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// GoImplementationMutation changes production implementation bytes, never the
// test oracle. File and Package are repository-relative; Test identifies one
// exact Go test/subtest and Assertion names its relevant failure observation.
// Rules: rules/compiler/compiler_testing.md sections 53-54,56-58,61.
type GoImplementationMutation struct {
	ID, Contract, File, Before, After, Package, Test, Assertion string
}

// RunGoImplementationMutations freezes implementation/oracle/fixture inputs in
// an isolated module and applies each single-site edit through Go's overlay.
// Every mutant gets a separately verified passing baseline. Only a normally
// failed named test with the required assertion counts as killed; compile errors,
// skips, missing tests, panics, truncation and deadlines cannot certify detection.
// No shared checkout file or source-language API is modified.
// Rules: rules/compiler/compiler_testing.md sections 37-38,43,53-54,56-58.
func RunGoImplementationMutations(ctx context.Context, root, goTool string, timeout time.Duration, mutations []GoImplementationMutation) ([]MutationResult, error) {
	if ctx == nil || !filepath.IsAbs(root) || !filepath.IsAbs(goTool) || timeout <= 0 || timeout > 5*time.Minute || len(mutations) == 0 || len(mutations) > 128 || !mutationProcessIsolationAvailable() {
		return nil, fmt.Errorf("mutation runner needs isolated-process support, explicit paths and bounded configuration")
	}
	if _, ok := ctx.Deadline(); !ok {
		return nil, fmt.Errorf("mutation campaign needs an explicit deadline")
	}
	seen := map[string]bool{}
	for _, m := range mutations {
		if strings.TrimSpace(m.ID) == "" || seen[m.ID] || strings.TrimSpace(m.Contract) == "" || !fs.ValidPath(m.File) || strings.Contains(m.File, "\\") || !strings.HasSuffix(m.File, ".go") || strings.HasSuffix(m.File, "_test.go") || !strings.HasPrefix(m.Package, "./internal/") || path.Dir(m.File) != strings.TrimPrefix(m.Package, "./") || m.Before == "" || m.Before == m.After || len(m.Before)+len(m.After) > 1<<20 || !strings.HasPrefix(m.Test, "Test") || strings.ContainsAny(m.Test, "\n\r\x00") || m.Assertion == "" {
			return nil, fmt.Errorf("invalid/duplicate implementation mutation %q", m.ID)
		}
		if _, err := regexp.Compile(m.Assertion); err != nil {
			return nil, fmt.Errorf("mutation %q has an invalid assertion pattern", m.ID)
		}
		seen[m.ID] = true
	}
	versionContext, cancelVersion := context.WithTimeout(ctx, min(timeout, 10*time.Second))
	tool, err := CaptureExternalTool(versionContext, "go-mutation-tool", "analysis", goTool, "version")
	cancelVersion()
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp("", "sec-implementation-mutations-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	module := filepath.Join(work, "module")
	identity, err := snapshotMutationModule(ctx, root, module)
	if err != nil {
		return nil, err
	}
	// Validate all edit sites against the same immutable snapshot before running
	// any baseline, so stale metadata cannot publish a misleading partial run.
	sources := map[string][]byte{}
	for _, m := range mutations {
		data, err := os.ReadFile(filepath.Join(module, filepath.FromSlash(m.File)))
		if err != nil || bytes.Count(data, []byte(m.Before)) != 1 {
			return nil, fmt.Errorf("mutation %q must match exactly one production edit site", m.ID)
		}
		sources[m.ID] = data
	}
	results := []MutationResult{}
	for index, m := range mutations {
		result := MutationResult{ID: m.ID, Contract: m.Contract, RunIdentity: identity + ":" + tool.ExecutableSHA256 + ":" + m.ID, Outcome: MutationInfrastructureFailure, Evidence: "mutation did not complete"}
		baseline := runMutationTest(ctx, module, work, goTool, timeout, m, "")
		if baseline.outcome != MutationSurvived {
			result.Outcome, result.Evidence = baseline.outcome, "baseline: "+baseline.detail
			results = append(results, result)
			continue
		}
		result.BaselinePassed = true
		backing := filepath.Join(work, fmt.Sprintf("mutant-%d.go", index))
		data := bytes.Replace(sources[m.ID], []byte(m.Before), []byte(m.After), 1)
		if err := os.WriteFile(backing, data, 0600); err != nil {
			return nil, err
		}
		overlay, err := json.Marshal(struct{ Replace map[string]string }{map[string]string{filepath.Join(module, filepath.FromSlash(m.File)): backing}})
		if err != nil {
			return nil, err
		}
		overlayPath := filepath.Join(work, "overlay.json")
		if err := os.WriteFile(overlayPath, overlay, 0600); err != nil {
			return nil, err
		}
		actual := runMutationTest(ctx, module, work, goTool, timeout, m, overlayPath)
		result.Outcome, result.Evidence = actual.outcome, m.File+": "+actual.detail
		if actual.outcome == MutationKilled {
			result.FailedAssertion = m.Test + ": " + m.Assertion
		}
		results = append(results, result)
	}
	versionContext, cancelVersion = context.WithTimeout(ctx, min(timeout, 10*time.Second))
	after, err := CaptureExternalTool(versionContext, "go-mutation-tool", "analysis", goTool, "version")
	cancelVersion()
	if err != nil {
		return nil, err
	}
	if err := CheckExternalTools([]ExternalToolEvidence{tool}, []ExternalToolEvidence{after}); err != nil {
		return nil, err
	}
	return results, nil
}

type mutationTestObservation struct {
	outcome MutationOutcome
	detail  string
}

// runMutationTest separates actual compilation from test execution. test2json's
// framed verbose protocol and exact test identity exclude unrelated failures and
// stdout echoes; callers still audit semantic assertion relevance independently.
// Rules: rules/compiler/compiler_testing.md sections 43,53-54,56-58.
func runMutationTest(ctx context.Context, module, work, goTool string, timeout time.Duration, m GoImplementationMutation, overlay string) mutationTestObservation {
	binary := filepath.Join(work, "mutant.test")
	if err := os.Remove(binary); err != nil && !os.IsNotExist(err) {
		return mutationTestObservation{MutationInfrastructureFailure, "cannot remove stale test executable"}
	}
	args := []string{"test", "-c", "-trimpath", "-mod=readonly", "-p=1", "-o", binary}
	if overlay != "" {
		args = append(args, "-overlay="+overlay)
	}
	args = append(args, m.Package)
	_, err, limited, timedOut := mutationCommand(ctx, module, goTool, timeout, args)
	if timedOut {
		return mutationTestObservation{MutationTimedOut, "compilation deadline exceeded"}
	}
	if limited {
		return mutationTestObservation{MutationInfrastructureFailure, "compilation output exceeded bounds"}
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ProcessState.Exited() {
			return mutationTestObservation{MutationUnbuildable, "implementation did not compile"}
		}
		return mutationTestObservation{MutationInfrastructureFailure, "compiler process failed to start or crashed"}
	}
	info, err := os.Lstat(binary)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return mutationTestObservation{MutationInfrastructureFailure, "compilation produced no test executable"}
	}
	parts := strings.Split(m.Test, "/")
	for i := range parts {
		parts[i] = "^" + regexp.QuoteMeta(parts[i]) + "$"
	}
	args = []string{"tool", "test2json", "-p", m.Package, "-t", binary, "-test.v=test2json", "-test.count=1", "-test.parallel=1", "-test.timeout=" + timeout.String(), "-test.run=" + strings.Join(parts, "/")}
	output, runErr, limited, timedOut := mutationCommand(ctx, module, goTool, timeout, args)
	if timedOut || bytes.Contains(output, []byte("panic: test timed out")) {
		return mutationTestObservation{MutationTimedOut, "test deadline exceeded"}
	}
	if limited {
		return mutationTestObservation{MutationInfrastructureFailure, "test output exceeded bounds"}
	}
	return classifyMutationTest(output, runErr, m)
}

// classifyMutationTest refuses process/protocol defects as semantic kills. A
// surviving implementation remains a survivor, never automatically equivalent.
// Rules: rules/compiler/compiler_testing.md sections 53-54,58.
func classifyMutationTest(output []byte, runErr error, m GoImplementationMutation) mutationTestObservation {
	decoder := json.NewDecoder(bytes.NewReader(output))
	started, passed, failed, skipped := false, false, false, false
	packagePassed, packageFailed := false, false
	var text strings.Builder
	for {
		var event struct{ Action, Package, Test, Output string }
		if err := decoder.Decode(&event); err == io.EOF {
			break
		} else if err != nil {
			return mutationTestObservation{MutationInfrastructureFailure, "invalid test observation protocol"}
		}
		if event.Package != m.Package {
			return mutationTestObservation{MutationInfrastructureFailure, "foreign package observation"}
		}
		if event.Test == "" {
			packagePassed = packagePassed || event.Action == "pass"
			packageFailed = packageFailed || event.Action == "fail"
		}
		if event.Test == m.Test {
			started = started || event.Action == "run"
			passed = passed || event.Action == "pass"
			failed = failed || event.Action == "fail"
			skipped = skipped || event.Action == "skip"
		}
		if event.Test == m.Test || strings.HasPrefix(event.Test, m.Test+"/") {
			text.WriteString(event.Output)
		}
		if strings.HasPrefix(event.Output, "panic:") || strings.HasPrefix(event.Output, "fatal error:") || strings.Contains(event.Output, "WARNING: DATA RACE") {
			return mutationTestObservation{MutationInfrastructureFailure, "test observer crashed or reported a race"}
		}
	}
	if !started || skipped || passed && failed || packagePassed == packageFailed {
		return mutationTestObservation{MutationInfrastructureFailure, "selected test missing, skipped or contradictory"}
	}
	if passed && packagePassed && runErr == nil {
		return mutationTestObservation{MutationSurvived, "selected test passed; survivor review required"}
	}
	var exit *exec.ExitError
	if failed && packageFailed && errors.As(runErr, &exit) && exit.ProcessState.Exited() && regexp.MustCompile(m.Assertion).MatchString(text.String()) {
		return mutationTestObservation{MutationKilled, "selected test failed its declared relevant assertion"}
	}
	return mutationTestObservation{MutationInfrastructureFailure, "failure not attributable to the declared assertion"}
}

// mutationCommand bounds each subprocess and drains bounded output, using a
// separate process group so cancellation cannot leave test descendants running.
// Rules: rules/compiler/compiler_testing.md sections 37-38,43,53,61.
func mutationCommand(parent context.Context, directory, tool string, timeout time.Duration, args []string) ([]byte, error, bool, bool) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Dir = directory
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=", "SEC_MUTATION_CAMPAIGN=")
	configureMutationProcess(cmd)
	cmd.WaitDelay = time.Second
	stdout, stderr := &verifierOutput{}, &verifierOutput{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	return stdout.data, err, stdout.truncated || stderr.truncated, ctx.Err() != nil
}

// snapshotMutationModule freezes Go implementation, embedded resources and
// test fixtures, including dirty inputs. The Sec library/manual/build trees are
// outside this Go-unit-test campaign; absent prerequisites cannot become passes.
// Rules: rules/compiler/compiler_testing.md sections 37-38,43,53-54,61.
func snapshotMutationModule(ctx context.Context, root, destination string) (string, error) {
	hash := sha256.New()
	total, files := int64(0), 0
	for _, relative := range []string{"go.mod", "go.sum", "internal", "testdata"} {
		if relative != "go.mod" {
			if _, err := os.Stat(filepath.Join(root, relative)); os.IsNotExist(err) {
				continue
			}
		}
		err := filepath.WalkDir(filepath.Join(root, relative), func(source string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			name, err := filepath.Rel(root, source)
			if err != nil {
				return err
			}
			target := filepath.Join(destination, name)
			if entry.IsDir() {
				return os.MkdirAll(target, 0700)
			}
			info, err := entry.Info()
			if err != nil || !entry.Type().IsRegular() || info.Size() > 16<<20 || files >= 30000 || total+info.Size() > 128<<20 {
				return fmt.Errorf("unsupported or excessive mutation snapshot input %q", name)
			}
			file, err := os.Open(source)
			if err != nil {
				return err
			}
			data, err := io.ReadAll(io.LimitReader(file, (16<<20)+1))
			closeErr := file.Close()
			if err != nil || closeErr != nil || len(data) > 16<<20 || total+int64(len(data)) > 128<<20 {
				return fmt.Errorf("cannot collect bounded snapshot input %q", name)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			if err := os.WriteFile(target, data, info.Mode().Perm()); err != nil {
				return err
			}
			fmt.Fprintf(hash, "%d:%s:%d:", len(name), name, len(data))
			hash.Write(data)
			total += int64(len(data))
			files++
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
