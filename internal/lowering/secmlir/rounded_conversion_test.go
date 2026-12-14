package secmlir

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// MD-047 rounded conversions reach the Sec MLIR dialect through the existing
// exact and checked numeric conversion operations on both scalar plans; the
// constant form is an already rounded constant.
//
// Rules:
//   - rules/types/units.md — § 30
//   - rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 44, 48–54, 71
func TestRoundedConversionEmits(t *testing.T) {
	source := `module main

enum RoundingMode {
    NearestEven
    NearestAwayFromZero
    TowardZero
    AwayFromZero
    Ceil
    Floor
}

type ConversionError union error {
    OutOfRange,
    InvalidScalar,
    PrecisionLoss,
}

fn Constant() int8 {
    return int8(-2.5, RoundingMode.Floor)
}

fn Bounded(x: int8) int16 {
    return int16(x, RoundingMode.Ceil)
}

fn Checked(x: int32) Result[int8, ConversionError] {
    let v := try int8(x, RoundingMode.NearestEven)
    return Ok(v)
}

fn main() int {
    return 0
}
`
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			plan := testPlan(width)
			p := parser.New(lexer.NewWithFile(source, "rounded.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			analyzer := sema.NewAnalyzerWithScalarPlan(plan)
			if errors := analyzer.Analyze(program); len(errors) != 0 {
				t.Fatal(errors)
			}
			module, err := semantic.Build(program, analyzer, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 23})
			if err != nil {
				t.Fatal(err)
			}
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			output, err := Emit(module, plan)
			if err != nil {
				t.Fatal(err)
			}
			text := string(output)
			if !strings.Contains(text, "convert_exact") && !strings.Contains(text, "convert-exact") || !strings.Contains(text, "convert_checked") && !strings.Contains(text, "convert-checked") {
				t.Fatalf("missing exact or checked conversion:\n%s", text)
			}
		})
	}
}

// Every RoundingMode on binary-float sources runs natively: the float.round
// kinds (including nearest-away and away-from-zero) round once, the range
// check applies to the rounded value, and NaN and the infinities fail with
// NonFinite before OutOfRange.
//
// Rules:
//   - rules/types/units.md — §§ 22.5, 30
//   - rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 67, 71–72
func TestRoundedFloatConversionNative(t *testing.T) {
	runRoundedConversionNative(t, "native.sec")
}

// Every RoundingMode on decimal and decimal128 sources runs natively through
// sec.decimal.to_integer: the value rounds once, exactly, by the mode
// (halfway cases, integral values, tiny fractions and values beyond a
// coefficient's digits) and the range check of signed and unsigned targets
// applies to the rounded value with ConversionError.OutOfRange.
//
// Rules:
//   - rules/types/units.md — §§ 22.5, 30
//   - rules/library/core-library.md — § 10.3
//   - rules/foundations/operators.md — § 27
func TestRoundedDecimalConversionNative(t *testing.T) {
	runRoundedConversionNative(t, "decimal_native.sec")
}

// runRoundedConversionNative lowers one rounded-conversion fixture to LLVM
// with the real tool and, on linux-amd64 with SEC_LEGACY_MLIR_BIN, builds and
// runs it with the shared native.c harness (exit 0 is success).
func runRoundedConversionNative(t *testing.T, name string) {
	tool := testsupport.RequireSecMLIROptPath(t)
	const fixture = "../../../testdata/semantic_ir/rounded_conversion/"
	source, err := os.ReadFile(fixture + name)
	if err != nil {
		t.Fatal(err)
	}
	plan := testPlan(64)
	p := parser.New(lexer.NewWithFile(string(source), fixture+name))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	analyzer := sema.NewAnalyzerWithScalarPlan(plan)
	if errors := analyzer.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := semantic.Build(program, analyzer, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 23})
	if err != nil {
		t.Fatal(err)
	}
	if err := semantic.Verify(module); err != nil {
		t.Fatal(err)
	}
	output, err := Emit(module, plan)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "rounded.mlir")
	llvm := filepath.Join(dir, "llvm.mlir")
	if err := os.WriteFile(input, output, 0600); err != nil {
		t.Fatal(err)
	}
	if data, err := exec.Command(tool, input, "--sec-lower-to-llvm=entry=", "--verify-each", "-o", llvm).CombinedOutput(); err != nil {
		t.Fatalf("LLVM lowering: %v\n%s", err, data)
	}
	bin := os.Getenv("SEC_LEGACY_MLIR_BIN")
	if bin == "" || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("native requires linux-amd64 and SEC_LEGACY_MLIR_BIN")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Fatal(err)
	}
	harness, err := filepath.Abs(fixture + "native.c")
	if err != nil {
		t.Fatal(err)
	}
	ir := filepath.Join(dir, "rounded.ll")
	object := filepath.Join(dir, "rounded.o")
	binary := filepath.Join(dir, "rounded-native")
	// The toolchain's own llc reads its textual IR (a NaN constant is
	// spelled +qnan, which an older system clang does not parse); clang
	// only links.
	for _, command := range [][]string{
		{filepath.Join(bin, "mlir-translate"), llvm, "--mlir-to-llvmir", "-o", ir},
		{filepath.Join(bin, "llc"), "-mtriple=x86_64-pc-linux-gnu", "-filetype=obj", "-relocation-model=pic", ir, "-o", object},
		{clang, "-target", "x86_64-pc-linux-gnu", object, harness, "-o", binary},
		{binary},
	} {
		if data, err := exec.Command(command[0], command[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", command[0], err, data)
		}
	}
}

// Unit quantities run natively (semantic_ir.md § 20): implicit exact
// conversions of integer, binary-float and decimal carriers through
// sec.unit.convert, and rounded conversions with a unit scale or offset from
// integer and decimal sources through sec.unit.to_integer, each from the
// exact rational value with one final rounding and the range check.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 20(1)-(6)
//   - rules/types/units.md — §§ 21, 28-30
func TestUnitConversionNative(t *testing.T) {
	runRoundedConversionNative(t, "unit_native.sec")
}
