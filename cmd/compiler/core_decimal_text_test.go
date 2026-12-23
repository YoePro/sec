package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// The R-format tests core declares for decimal and decimal128 run natively.
// They execute in a module of their own, because the native track does not
// build every other body of core yet.
// Rules: rules/library/core-library.md — § 10.7(1)-(5);
// rules/tooling/testing.md — § 28.
func TestCoreDecimalTextTestsRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	source, err := os.ReadFile(filepath.Join("..", "..", "sec", "core", "types_test.sec"))
	if err != nil {
		t.Fatal(err)
	}
	module, count := "module rtext\n", 0
	for _, block := range strings.Split(string(source), "\ntest \"")[1:] {
		if strings.HasPrefix(block, "decimal") {
			module, count = module+"\ntest \""+block+"\n", count+1
		}
	}
	if count < 9 {
		t.Fatalf("core declares %d decimal text tests, want at least 9", count)
	}
	dir := writeTestModule(t, map[string]string{"rtext_test.sec": module})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitSuccess || strings.Count(out.String(), "PASS  ") != count {
		t.Fatalf("status = %d, want %d passed tests\n%s", status, count, out.String())
	}
}
