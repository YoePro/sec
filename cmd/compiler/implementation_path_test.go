package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// quoteImplementationPathShell quotes test-owned paths as single shell words,
// including apostrophes; wrapper scripts never interpolate Sec source or args.
// Rules: rules/compiler/compiler_testing.md §§43,47,53–54.
func quoteImplementationPathShell(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// TestCompilerRequiredImplementationPath requires observable execution of the
// real Sec lowering driver, then proves a failing required driver cannot silently
// route to another backend. Artifact execution is an independent semantic oracle.
// The wrapper forwards exact argv and records completion only after the actual
// --sec-lower-to-llvm invocation returns; mere artifact existence is no path proof.
// Rules: rules/compiler/compiler_testing.md §§20,25,47,53–54;
// rules/compiler/compiler_pipeline.md §§32–34; codex.md — One compilation track.
func TestCompilerRequiredImplementationPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test transport uses a POSIX tool wrapper")
	}
	driver := testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	want := testsupport.ImplementationPathExpectation{RequiredPath: "semantic-ir/sec-mlir/llvm", RequiredStages: []string{"sec-to-llvm"}, ForbiddenPaths: []string{"legacy-llvm", "legacy-mlir"}, ForbidFallback: true}
	for _, blocked := range []bool{false, true} {
		name := "actual-driver"
		if blocked {
			name = "required-driver-fails"
		}
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			log := filepath.Join(directory, "path.log")
			output := filepath.Join(directory, "program")
			fail := "false"
			if blocked {
				fail = "true"
			}
			script := fmt.Sprintf(`#!/bin/sh
lowering=false
for arg do
 case "$arg" in --sec-lower-to-llvm=*) lowering=true;; esac
done
if [ "$lowering" != true ]; then exec %s "$@"; fi
if [ %s = true ]; then
 printf 'failed\n' >> %s
 printf 'path-test: rejected required lowering\n' >&2
 exit 1
fi
%s "$@"
status=$?
if [ "$status" -eq 0 ]; then printf 'completed\n' >> %s; else printf 'failed\n' >> %s; fi
exit "$status"
`, quoteImplementationPathShell(driver), fail, quoteImplementationPathShell(log), quoteImplementationPathShell(driver), quoteImplementationPathShell(log), quoteImplementationPathShell(log))
			if err := os.WriteFile(filepath.Join(directory, "sec-mlir-opt"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			_, stderr, status := runCLIForDiagnostics(t, "build", "../../testdata/build/native/add.sec", "--mlir-bin", directory, "-o", output)
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatalf("required lowering not observed: %v; status=%d stderr=%s", err, status, stderr)
			}
			var events []testsupport.ImplementationPathEvent
			for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				observed := testsupport.ImplementationStageStatus(line)
				if observed != testsupport.ImplementationStageCompleted && observed != testsupport.ImplementationStageFailed {
					t.Fatal("malformed actual-path evidence", line)
				}
				events = append(events, testsupport.ImplementationPathEvent{Path: want.RequiredPath, Stage: "sec-to-llvm", Status: observed})
			}
			if blocked {
				if status != 4 || !strings.Contains(stderr, "path-test: rejected required lowering") {
					t.Fatalf("required path failure masked: %d %s", status, stderr)
				}
				if testsupport.CheckImplementationPath(want, events) == nil {
					t.Fatal("failed path certified")
				}
				if _, err := os.Stat(output); !os.IsNotExist(err) {
					t.Fatal("failed required route produced an artifact", err)
				}
				return
			}
			if status != 0 {
				t.Fatalf("actual build failed: %d %s", status, stderr)
			}
			if err := testsupport.CheckImplementationPath(want, events); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err = exec.CommandContext(ctx, output).Run()
			var exit *exec.ExitError
			if ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() != 5 {
				t.Fatalf("independent program result: %v; context=%v", err, ctx.Err())
			}
		})
	}
}
