package main

import (
	"errors"
	"os/exec"
	"testing"

	"sec/internal/testsupport"
)

// TestMatchFlowNative follows the same return/continuation fixture through the
// one compilation track, covering both payload states, aliases and loop break.
// Rules: rules/control-flow/flowcontrol_match.md — §§18–24,34;
// rules/compiler/compiler_pipeline.md — §§32–34.
func TestMatchFlowNative(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	err := runNativeProgram(t, "../../testdata/control_flow/match_consumers/native.sec")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("status=%v, want 42", err)
	}
}
