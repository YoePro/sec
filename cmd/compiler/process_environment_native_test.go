package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"sec/internal/testsupport"
)

// os/env reads the live environment of the process natively, and os/dirs uses
// it when no environment is given. Each child gets exactly the listed entries,
// so values that are not UTF-8, repeated names, entries without a name or a
// separator and an empty environment are all covered. The exit status names
// the failing case of process_environment.sec. exec.Cmd removes repeated
// names, so the children are started with os.StartProcess.
// Rules: sec/stdlib/os/env/std-os-env.md — §§ 4.3, 6, 8, 9;
// sec/stdlib/os/dirs/std-os-dirs.md — § 5; rules/foundations/grammar.md — § 88.
func TestProcessEnvironmentRunsNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	program := filepath.Join(t.TempDir(), "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/build/native/process_environment.sec", "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	for _, test := range []struct {
		name    string
		entries []string
	}{
		{"plain", []string{"CASE=plain", "TEXT=å=ä b", "EMPTY=", "HOME=/home/a"}},
		{"undecodable", []string{"CASE=undecodable", "RAW=\xff"}},
		{"repeated name", []string{"CASE=malformed", "A=1", "A=2"}},
		{"no separator", []string{"CASE=malformed", "junk"}},
		{"no name", []string{"CASE=malformed", "=x"}},
		{"empty", []string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if code := exitCodeWithEnvironment(t, program, test.entries); code != 0 {
				t.Fatalf("status = %d, want 0", code)
			}
		})
	}
}

// exitCodeWithEnvironment runs program with exactly the given native entries.
// Rules: sec/stdlib/os/env/std-os-env.md — § 9.
func exitCodeWithEnvironment(t *testing.T, program string, entries []string) int {
	t.Helper()
	process, err := os.StartProcess(program, []string{program}, &os.ProcAttr{Env: entries})
	if err != nil {
		t.Fatal(err)
	}
	state, err := process.Wait()
	if err != nil {
		t.Fatal(err)
	}
	return state.ExitCode()
}
