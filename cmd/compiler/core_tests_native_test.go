package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// Every test core declares runs natively in the core module itself: the
// bool and byte texts, DecodeUtf8 and the R text of decimal and decimal128.
// Only what the selected tests reach is built, so a core body the native
// track cannot build yet does not stop them.
// Rules: rules/library/core-library.md — §§ 5.4, 6, 8, 10.7(1)-(5);
// rules/tooling/testing.md — §§ 4, 28.7.
func TestCoreTestsRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var out bytes.Buffer
	status := runTestCommand([]string{filepath.Join("..", "..", "sec", "core")}, &out)
	passed := strings.Count(out.String(), "PASS  ")
	if status != testExitSuccess || passed < 32 {
		t.Fatalf("status = %d, %d passed, want every one of at least 32\n%s", status, passed, out.String())
	}
	for _, group := range []string{"bool.ToString", "byte.ToString", "DecodeUtf8", "decimal.ToString", "decimal128.ToString"} {
		if !strings.Contains(out.String(), "core \""+group) {
			t.Errorf("no test of %s ran", group)
		}
	}
}
