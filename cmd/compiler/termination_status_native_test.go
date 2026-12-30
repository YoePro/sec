package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"sec/internal/testsupport"
)

// The status a program returns reaches whoever started it: zero stays zero, a
// status the system can report is unchanged, and any other one becomes the
// failure status 1. A status whose low bits are zero is the case a plain
// narrowing would turn into success.
// Rules: rules/compiler/initialization.md — § 23.
func TestTerminationStatusKeepsFailure(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for name, test := range map[string]struct {
		status string
		want   int
	}{
		"zero":            {"0", 0},
		"one":             {"1", 1},
		"largest direct":  {"255", 255},
		"low byte zero":   {"256", 1},
		"beyond a byte":   {"300", 1},
		"low word zero":   {"4294967296", 1},
		"negative":        {"-1", 1},
		"negative, zeros": {"-256", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// The status passes through a call, so that the mapping runs in the program.
			source := filepath.Join(t.TempDir(), "status.sec")
			text := "module main\n\nfn Status(value: int) int {\n    return value\n}\n\nfn main() int {\n    return Status(" + test.status + ")\n}\n"
			if err := os.WriteFile(source, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			err := runNativeProgram(t, source)
			got := 0
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				got = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("status %s was reported as %d, want %d", test.status, got, test.want)
			}
		})
	}
}
