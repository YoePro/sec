package main

import (
	"errors"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// contractSweepPredicate is one contract of the sweep with its reference
// evaluation over exact integers.
type contractSweepPredicate struct {
	spelling, kind string
	holds          func(*big.Int) bool
}

// contractWidthSweep writes one program that converts boundary values of
// every integer width into types with range, odd, even, multipleOf and in
// contracts at the ends of that width. Each expected result is the first
// failing contract computed here with exact integers, so the program is a
// differential test of the lowered predicates: main returns 42, or the
// one-based position of the integer type that disagrees. pointerBits is the
// width of the target-sized int and uint.
// Rules: rules/types/contracts.md — §§ 4–7, 13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14, 29, 32.
func contractWidthSweep(pointerBits uint) string {
	type integer struct {
		name   string
		bits   uint
		signed bool
	}
	integers := []integer{{"int", pointerBits, true}, {"uint", pointerBits, false}}
	for _, bits := range []uint{8, 16, 32, 64, 128, 256} {
		integers = append(integers, integer{fmt.Sprintf("int%d", bits), bits, true}, integer{fmt.Sprintf("uint%d", bits), bits, false})
	}
	number := func(value int64) *big.Int { return big.NewInt(value) }
	plus := func(value *big.Int, offset int64) *big.Int { return new(big.Int).Add(value, number(offset)) }
	odd := func(value *big.Int) bool { return value.Bit(0) == 1 }
	var declarations, body strings.Builder
	body.WriteString("fn main() int {\n")
	for position, typ := range integers {
		low, high := number(0), new(big.Int).Lsh(number(1), typ.bits)
		if typ.signed {
			high = new(big.Int).Lsh(number(1), typ.bits-1)
			low = new(big.Int).Neg(high)
		}
		high = plus(high, -1)
		divisor := new(big.Int).Div(high, number(3))
		divisor.SetBit(divisor, 0, 1)
		inside := func(low, high *big.Int) func(*big.Int) bool {
			return func(value *big.Int) bool { return value.Cmp(low) >= 0 && value.Cmp(high) <= 0 }
		}
		members := []*big.Int{low, plus(high, -1), number(5)}
		families := [][]contractSweepPredicate{
			{
				{fmt.Sprintf("range %s..%s", plus(low, 2), plus(high, -2)), "Range", inside(plus(low, 2), plus(high, -2))},
				{"odd", "Odd", odd},
				{"multipleOf " + divisor.String(), "MultipleOf", func(value *big.Int) bool { return new(big.Int).Rem(value, divisor).Sign() == 0 }},
			},
			{
				{fmt.Sprintf("range %s..<%s", plus(low, 1), high), "Range", inside(plus(low, 1), plus(high, -1))},
				{"even", "Even", func(value *big.Int) bool { return !odd(value) }},
			},
			{
				{fmt.Sprintf("in [%s, %s, %s]", members[0], members[1], members[2]), "In", func(value *big.Int) bool {
					return slices.ContainsFunc(members, func(member *big.Int) bool { return member.Cmp(value) == 0 })
				}},
			},
		}
		probes := []*big.Int{low, plus(low, 1), plus(low, 2), plus(low, 3), number(0), number(1), number(5), number(6), divisor, plus(high, -3), plus(high, -2), plus(high, -1), high}
		fmt.Fprintf(&body, "    if !Sweep%d() { return %d }\n", position, position+1)
		sweep := fmt.Sprintf("fn Sweep%d() bool {\n", position)
		for family, predicates := range families {
			name := fmt.Sprintf("T%dF%d", position, family)
			fmt.Fprintf(&declarations, "type %s %s", name, typ.name)
			for _, predicate := range predicates {
				declarations.WriteString(" " + predicate.spelling)
			}
			fmt.Fprintf(&declarations, "\nfn Check%s(value: %s) int {\n    let checked := try %s(value) {\n        Err(error) => return Reason(error)\n    }\n    if %s(checked) != value { return 9999 }\n    return 0\n}\n", name, typ.name, name, typ.name)
			for _, value := range probes {
				expected := 0
				for index, predicate := range predicates {
					if !predicate.holds(value) {
						expected = contractSweepCodes[predicate.kind] + index
						break
					}
				}
				sweep += fmt.Sprintf("    if Check%s(%s) != %d { return false }\n", name, value, expected)
			}
		}
		declarations.WriteString(sweep + "    return true\n}\n")
	}
	body.WriteString("    return 42\n}\n")
	reason := `fn Reason(error: ConversionError) int {
    match error {
        ConversionError.Contract(contract) => return Violation(contract)
        _ => return 1000
    }
}
fn Violation(contract: ContractError) int {
    match contract {
        ContractError.Violation { Kind: kind, DeclarationIndex: index } => {
            let mut code := 900
`
	for _, kind := range []string{"Range", "In", "Odd", "Even", "MultipleOf"} {
		reason += fmt.Sprintf("            if kind == ContractKind.%s { code = %d }\n", kind, contractSweepCodes[kind])
	}
	reason += `            if index == 1 { code += 1 }
            if index == 2 { code += 2 }
            return code
        }
        ContractError.Arithmetic(_) => return 9997
    }
}
`
	return "module main\n" + declarations.String() + reason + body.String()
}

// contractSweepCodes are the result codes of a violated kind; the
// declaration index is added.
var contractSweepCodes = map[string]int{"Range": 10, "In": 20, "Odd": 30, "Even": 40, "MultipleOf": 50}

// P22-31/35: contract predicates agree with exact reference arithmetic for
// target-sized and 8-256-bit integers, with the first failing kind and index,
// at the default schema and at schema 18; the 32-bit target emits its own
// target-sized bounds, and repeated emission is byte-identical.
// Rules: rules/types/contracts.md — §§ 4–7, 13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14, 29, 32–33.
func TestNamedContractWidthSweep(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	write := func(t *testing.T, bits uint) string {
		source := filepath.Join(t.TempDir(), "sweep.sec")
		if err := os.WriteFile(source, []byte(contractWidthSweep(bits)), 0o600); err != nil {
			t.Fatal(err)
		}
		return source
	}
	run := func(t *testing.T) {
		if _, err := exec.LookPath("clang"); err != nil {
			t.Skip("clang unavailable")
		}
		var exit *exec.ExitError
		if err := runNativeProgram(t, write(t, 64)); !errors.As(err, &exit) || exit.ExitCode() != 42 {
			t.Fatalf("status = %v, want 42 (another status is the position of the integer type)", err)
		}
	}
	t.Run("default-schema", run)
	t.Run("schema-18", func(t *testing.T) {
		t.Setenv("SEC_TEST_DIALECT_SCHEMA", "18")
		run(t)
	})
	t.Run("32-bit", func(t *testing.T) {
		source := write(t, 32)
		if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "--target", "linux-armv7", "-o", "-"); code != 0 {
			t.Fatalf("emit-llvm: %d %s", code, stderr)
		}
		first, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "--target", "linux-armv7", "-o", "-")
		second, _, _ := runCLIForDiagnostics(t, "emit-sec-mlir", source, "--target", "linux-armv7", "-o", "-")
		if code != 0 || first != second || first == "" {
			t.Fatalf("emit-sec-mlir is not deterministic: %d %s", code, stderr)
		}
	})
}

// P22-34: local specific and catch-all handlers receive the exact nested
// payload, an owned carrier keeps its old value when a check fails, a
// constrained enum admits every alias of its members, and multipleOf -1 is
// proven for the signed minimum; both schemas agree.
// Rules: rules/types/contracts.md — §§ 5, 12, 13.1; rules/declarations/enums.md — § 7;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 18–21, 29, 31.
func TestNamedContractControlFlowRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, schema := range []string{"", "18"} {
		t.Setenv("SEC_TEST_DIALECT_SCHEMA", schema)
		var exit *exec.ExitError
		if err := runNativeProgram(t, "../../testdata/build/native/named_contract_control_flow.sec"); !errors.As(err, &exit) || exit.ExitCode() != 42 {
			t.Fatalf("schema %q: status = %v, want 42 (another status names the failing case)", schema, err)
		}
	}
	wrong := filepath.Join(t.TempDir(), "wrong.sec")
	if err := os.WriteFile(wrong, []byte("module main\ntype Percent int range 0..100\nfn Convert(x: int) Result[Percent, ContractError] {\n    return Ok(try Percent(x))\n}\nfn main() int { return 0 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runCLIForDiagnostics(t, "check", wrong); code == 0 || !strings.Contains(stderr, "S1093") {
		t.Fatalf("propagation into the wrong error type: %d %s", code, stderr)
	}
}

// An explicit conversion between a named integer and an integer or named
// integer of another width runs on the carriers; only a carrier domain that
// does not fit the target has a failure edge.
// Rules: rules/types/types.md — §§ 22.1, 25; rules/types/contracts.md — §§ 12, 13.
func TestNamedIntegerWidthConversionRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, "../../testdata/build/native/named_integer_width_conversion.sec"); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("status = %v, want 42 (another status names the failing case)", err)
	}
}

// P22-26/34: runtime membership of a named string compares content in
// declaration order, combines with inherited and local length contracts, and
// reports the first violated contract; a literal conversion is proven.
// Rules: rules/types/contracts.md — §§ 5, 9, 12, 13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 14, 15.
func TestNamedStringMembershipRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, schema := range []string{"", "18"} {
		t.Setenv("SEC_TEST_DIALECT_SCHEMA", schema)
		var exit *exec.ExitError
		if err := runNativeProgram(t, "../../testdata/build/native/named_string_membership.sec"); !errors.As(err, &exit) || exit.ExitCode() != 42 {
			t.Fatalf("schema %q: status = %v, want 42 (another status names the failing case)", schema, err)
		}
	}
	// Without try the violation is the ContractFailure trap.
	violating := filepath.Join(t.TempDir(), "untried.sec")
	if err := os.WriteFile(violating, []byte("module main\ntype Label string in [\"ab\", \"cd\"]\nfn Make(value: string) Label { return Label(value) }\nfn main() int {\n    discard Make(\"ab\")\n    discard Make(\"x\")\n    return 42\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, violating); !errors.As(err, &exit) || exit.Exited() {
		t.Fatalf("violation: status = %v, want the ContractFailure trap", err)
	}
}
