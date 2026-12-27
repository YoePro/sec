package main

import (
	"context"
	"errors"
	"os/exec"
	"testing"
	"time"
)

// Normal shutdown destroys the statics after main has cleaned up its own
// scope, before the status is returned: a value whose free uses another
// static goes first, every generic instance has its own storage, a replaced value was destroyed at its replacement, and
// the statics of imported modules and their functions are destroyed once.
// Rules: rules/declarations/static.md — § 20;
// rules/compiler/initialization.md — §§ 29, 31-33; rules/memory/destruction.md — § 23(5).
func TestStaticsAreDestroyedAtShutdown(t *testing.T) {
	for _, test := range []struct {
		fixture, output string
		status          int
	}{
		{"static_shutdown.sec", "blgizaa", 7},
		{"imported_statics/main.sec", "Xhsf21SYtH", 0},
		{"generic_statics_shutdown.sec", "bcayxl", 0},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			t.Parallel()
			program := buildNativeFixture(t, test.fixture)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, program).Output()
			status := 0
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				status = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if string(output) != test.output || status != test.status {
				t.Fatalf("output %q, status %d; want %q, %d", output, status, test.output, test.status)
			}
		})
	}
}
