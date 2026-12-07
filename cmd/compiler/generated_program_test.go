package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// TestGeneratedMetamorphicPrograms compares real source-to-binary execution with
// an independently verified exact oracle, rather than considering equal compiler
// outputs proof of correctness. A flipped result guard must fail with exit 1.
// Rules: rules/compiler/compiler_testing.md §§25,27,32,40,43,53–54;
// rules/foundations/operators.md §§18–21.
func TestGeneratedMetamorphicPrograms(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	cases, err := testsupport.GenerateIntegerCases(20261207, 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		variants, err := c.Variants()
		if err != nil {
			t.Fatal(c.ID, err)
		}
		for index, variant := range variants {
			t.Run(variant.ID, func(t *testing.T) { checkGeneratedProgram(t, variant.Source, 0) })
			if c.Index == 0 && index == 0 {
				control := strings.Replace(variant.Source, " == int32(", " != int32(", 1)
				if control == variant.Source {
					t.Fatal("missing independent oracle guard")
				}
				t.Run("wrong-oracle-control", func(t *testing.T) { checkGeneratedProgram(t, control, 1) })
			}
		}
	}
}

// checkGeneratedProgram gives each concrete seed/transformation isolated source
// and artifact paths and a bounded runtime. Compilation failure, missing tools,
// crashes and timeouts cannot count as semantic equivalence.
// Rules: rules/compiler/compiler_testing.md §§25,32,37–38,43,53–54.
func checkGeneratedProgram(t *testing.T, source string, wantExit int) {
	t.Helper()
	directory := t.TempDir()
	input, output := filepath.Join(directory, "generated.sec"), filepath.Join(directory, "program")
	if err := os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	buildContext, stopBuild := context.WithTimeout(context.Background(), 30*time.Second)
	defer stopBuild()
	build := exec.CommandContext(buildContext, os.Args[0], "-test.run=^TestLexerCLIProcess$", "--", "build", input, "-o", output)
	build.Env = append(os.Environ(), "SEC_LEXER_CLI_TEST_PROCESS=1")
	if diagnostics, err := build.CombinedOutput(); err != nil {
		t.Fatalf("generated build failed: %v context=%v\n%s\nsource:\n%s", err, buildContext.Err(), diagnostics, source)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	observation, err := exec.CommandContext(ctx, output).CombinedOutput()
	gotExit := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("execution infrastructure failure: %v", err)
		}
		gotExit = exit.ExitCode()
	}
	if ctx.Err() != nil || gotExit != wantExit || len(observation) != 0 {
		t.Fatalf("independent generated oracle: exit=%d want=%d context=%v output=%q\nsource:\n%s", gotExit, wantExit, ctx.Err(), observation, source)
	}
}
