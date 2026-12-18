package mlir

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
	script := fmt.Sprintf("#!/bin/sh\n[ \"$1\" = %q ] && [ \"$2\" = --sec-verify-checked-integer-guards ] && [ \"$3\" = --sec-verify-result-guards ] && [ \"$4\" = --sec-verify-try-handlers ] && [ \"$5\" = --sec-verify-union-guards ] && [ \"$6\" = --sec-verify-match-cfg ] && [ \"$7\" = --sec-verify-numeric-conversions ] && [ \"$8\" = --sec-verify-strings ] && [ \"$9\" = --sec-verify-string-materialization ] && [ \"${10}\" = --sec-verify-resolved-layouts ] && [ \"${11}\" = --sec-verify-representation-lowering ] && [ \"${12}\" = --sec-verify-layout-obligations ] && [ \"${13}\" = --sec-verify-decimal-values ] && [ \"${14}\" = --sec-verify-decimal-guards ] && [ \"${15}\" = --sec-verify-decimal-conversions ] && [ \"${16}\" = --sec-verify-named-contracts ] && [ \"${17}\" = -o ] && [ \"${18}\" = %q ]\n", input, os.DevNull)
	if err := os.WriteFile(tool, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	if err := NewToolchain(dir).VerifySec(input); err != nil {
		t.Fatalf("VerifySec failed: %v", err)
	}
}
