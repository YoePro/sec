package mlir

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVerifySecUsesSecAwareDriver(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a POSIX fake executable")
	}

	dir := t.TempDir()
	input := filepath.Join(dir, "input.mlir")
	if err := os.WriteFile(input, []byte("module {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(dir, "sec-mlir-opt")
	expected := strings.Join([]string{input,
		"--sec-verify-checked-integer-guards",
		"--sec-verify-result-guards",
		"--sec-verify-try-handlers",
		"--sec-verify-union-guards",
		"--sec-verify-match-cfg",
		"--sec-verify-numeric-conversions",
		"--sec-verify-strings",
		"--sec-verify-string-materialization",
		"--sec-verify-resolved-layouts",
		"--sec-verify-representation-lowering",
		"--sec-verify-layout-obligations",
		"--sec-verify-physical-references",
		"--sec-verify-physical-descriptors",
		"--sec-verify-reference-discharges",
		"--sec-verify-call-abi-plans",
		"--sec-verify-ffi-boundaries",
		"--sec-verify-abi-compatibility",
		"--sec-verify-decimal-values",
		"--sec-verify-decimal-guards",
		"--sec-verify-decimal-conversions",
		"--sec-verify-named-contracts",
		"-o", os.DevNull}, " ")
	script := fmt.Sprintf("#!/bin/sh\n[ \"$*\" = %q ]\n", expected)
	if err := os.WriteFile(tool, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	if err := NewToolchain(dir).VerifySec(input); err != nil {
		t.Fatalf("VerifySec failed: %v", err)
	}
}
