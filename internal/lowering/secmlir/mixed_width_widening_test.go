package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// Mixed widths of one plain numeric family widen to the wider type (owner
// decision 2026-11-28): int32 + int64 is int64, float32 * float64 is
// float64, decimal + decimal128 is decimal128, and comparisons compare in the
// wider type. The narrower operand converts exactly before the operation:
// integers and floats with numeric.convert-exact under the compiler's
// widening proof, decimal with the new decimal.widen. Everything verifies in
// Semantic IR and in the real dialect.
// Rules: rules/foundations/operators.md — § 17(7)–(8).
func TestMixedWidthOperandsWidenToTheWiderType(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

fn Integers(a: int32, b: int64) int64 {
    return a + b
}

fn Unsigned(a: uint8, b: uint64) uint64 {
    return b % a
}

fn Floats(a: float32, b: float64) float64 {
    return a * b
}

fn Decimals(a: decimal, b: decimal128) Result[decimal128, ArithmeticError] {
    return Ok(try a + b)
}

fn Compare(a: int16, b: int64, c: decimal, d: decimal128, e: float32, f: float64) bool {
    return a < b && c <= d && e != f
}

fn main() int {
    return 0
}
`
	module, err := buildPackage19Source(t, source, "amd64", 64)
	if err != nil {
		t.Fatal(err)
	}
	if err := semantic.Verify(module); err != nil {
		t.Fatal(err)
	}
	text := semantic.Format(module)
	if got := strings.Count(text, "numeric.convert-exact"); got != 5 {
		t.Fatalf("want five exact integer/float widenings (one per mixed integer/float operator), got %d:\n%s", got, text)
	}
	if got := strings.Count(text, "decimal.widen"); got != 2 {
		t.Fatalf("want two decimal widenings, got %d:\n%s", got, text)
	}
	for _, want := range []string{"compiler-widening", "coefficient-bits=128", "decimal.compare le"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	output, err := EmitWithOptions(module, testPlan(64), EmitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(output), `"sec.decimal.widen"`) {
		t.Fatalf("missing sec.decimal.widen:\n%s", output)
	}
	verify := exec.Command(tool, "-", "--sec-verify-checked-integer-guards", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, output)
	}

	// Widening never crosses families, never narrows a result and never
	// widens a compound-assignment target (§ 17(9)–(10)).
	for _, item := range []struct{ body, want string }{
		{"fn F(a: int32, b: uint64) uint64 {\n    return a + b\n}\n", "cannot apply operator +"},
		{"fn F(a: int32, b: int64) int32 {\n    return a + b\n}\n", "got int64"},
		{"fn F(a: int32, b: int64) void {\n    let mut x := a\n    x += b\n}\n", "cannot add int64 to int32"},
		{"fn F(a: float32, b: decimal) bool {\n    return a + b > a\n}\n", "cannot"},
	} {
		parsed := parser.New(lexer.NewWithFile("module main\n\n"+item.body+"\nfn main() int {\n    return 0\n}\n", "source.sec")).Parse()
		errors := sema.NewAnalyzer().Analyze(parsed.Program)
		if len(errors) == 0 || !strings.Contains(errors[0].Message, item.want) {
			t.Errorf("%q: want %q, got %v", item.body, item.want, errors)
		}
	}
}
