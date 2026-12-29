package secmlir

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

const callableEmitSource = `module main
fn Double(v: int) int { return v * 2 }
fn Apply(f: fn(int) int, v: int) int { return f(v) }
fn Count(f: mut fn(int) int) int { return f(1) }
fn main() int {
    let mut total := 0
    let small: int16 := 3
    let on := true
    let pair := capture(small, on) fn(v: int) int {
        if on { return v + int(small) }
        return v
    }
    let mut add := capture(ref mut total) fn(v: int) int {
        *total += v
        return *total
    }
    return Apply(pair, 1) + add(2) + Count(Double)
}
`

// TestCallableValuesVerifyWithRealDialect emits functions, closures and
// strengthened values on 32- and 64-bit plans and has the dialect verify them;
// an older schema refuses function values by name.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 1–6;
// rules/memory/layout.md — § 23A.
func TestCallableValuesVerifyWithRealDialect(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			arch := "amd64"
			if width == 32 {
				arch = "armv7"
			}
			module, err := buildPackage19TargetSource(t, callableEmitSource, "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: callableSchema})
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				`!sec.callable<"fn(int) int">`, `sec.callable_slot = "fn(int) int"`, `"sec.callable.function"() <{target = @`,
				`modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 2>`, `modes = ["mutable-borrow"], offsets = array<i64: 0>`,
				`<{index = 1 : i32, offset = 2 : i64}>`, `"sec.callable.strengthen"(`,
			} {
				if !strings.Contains(string(output), want) {
					t.Errorf("no %s", want)
				}
			}
			verify := exec.Command(tool, "--sec-verify-ownership", "--sec-verify-destruction-plans", "-", "-o", os.DevNull)
			verify.Stdin = bytes.NewReader(output)
			if result, err := verify.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s\n%s", err, result, output)
			}
			_, err = EmitWithOptions(module, plan, EmitOptions{DialectVersion: callableSchema - 1})
			var unsupported *UnsupportedLoweringError
			if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "function values require schema 25") {
				t.Errorf("schema 24 gave %v", err)
			}
		})
	}
}
