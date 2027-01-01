package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// TestLambdaMatrixRuns builds every valid program of the lambda matrix for the
// host and runs it: each checks its own values and destructions.
// Rules: rules/declarations/lambda-functions.md — §§ 4–36, 38, 48; rules/compiler/llvm_lowering.md — § 1.
func TestLambdaMatrixRuns(t *testing.T) {
	runSourceMatrix(t, "lambda_matrix")
}

// TestGenericMatrixRuns does the same for generic programs, whose instances
// have symbols, statics, layouts and destructions of their own.
// Rules: rules/declarations/generics.md — §§ 4–9, 16–29, 39.
func TestGenericMatrixRuns(t *testing.T) {
	runSourceMatrix(t, "generic_matrix")
}

// runSourceMatrix builds and runs every valid program of one matrix, four at a
// time.
// Rules: rules/compiler/compiler_testing.md — §§ 33, 64.
func runSourceMatrix(t *testing.T, matrix string) {
	t.Helper()
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	cases, err := testsupport.LoadSourceMatrix("../../testdata/" + matrix)
	if err != nil {
		t.Fatal(err)
	}
	running := make(chan struct{}, 4)
	for _, test := range cases {
		if test.Want != "" {
			continue
		}
		t.Run(test.Name, func(t *testing.T) {
			t.Parallel()
			running <- struct{}{}
			defer func() { <-running }()
			program := filepath.Join(t.TempDir(), test.Name)
			if _, stderr, code := runCLIForDiagnostics(t, "build", test.Path, "-o", program); code != 0 {
				t.Fatalf("build: %d %s", code, stderr)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := exec.CommandContext(ctx, program).Run(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
