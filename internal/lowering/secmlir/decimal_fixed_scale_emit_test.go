package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// MD-049 (sec_mlir_dialect.md § 44(2)): the module records the frozen scale
// of every fixed-scale named decimal type, the emitted module passes
// --sec-verify-decimal-values, and the verifier rejects the same module once
// a constant of the type is moved off its grid.
func TestFixedScaleDecimalTableIsEmittedAndVerified(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

type Cents decimal scale 2
type Coarse decimal scale -2

fn Price() Cents {
    return 1.5m
}

fn Lot() Coarse {
    return 1200m
}

fn main() int {
    return 0
}
`
	module, err := buildPackage19Source(t, source, "amd64", 64)
	if err != nil {
		t.Fatal(err)
	}
	output, err := EmitWithOptions(module, testPlan(64), EmitOptions{DialectVersion: 17})
	if err != nil {
		t.Fatal(err)
	}
	text := string(output)
	for _, want := range []string{
		`sec.decimal_fixed_scales = {"main::Cents" = 2 : i32, "main::Coarse" = -2 : i32}`,
		`<{coefficient = "150", lexeme = "1.5m", scale = 2 : i32}> : () -> !sec.named<"main::Cents", !sec.decimal>`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	verify := func(module string) ([]byte, error) {
		command := exec.Command(tool, "-", "--sec-verify-decimal-values", "-o", os.DevNull)
		command.Stdin = strings.NewReader(module)
		return command.CombinedOutput()
	}
	if result, err := verify(text); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, text)
	}
	tampered := strings.Replace(text, `<{coefficient = "150", lexeme = "1.5m", scale = 2 : i32}>`, `<{coefficient = "15", lexeme = "1.5m", scale = 1 : i32}>`, 1)
	result, err := verify(tampered)
	if err == nil || !bytes.Contains(result, []byte("constant of a fixed-scale type has scale 1, want 2")) {
		t.Fatalf("off-grid constant was accepted: %v\n%s", err, result)
	}
}
