package sema

import (
	"fmt"
	"math"
	"math/big"
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestDecimalConstantConversionInfrastructure distinguishes exact decimal
// values from binary literal shaping, including selected-width range failures
// and extreme legal/illegal scale spellings under ordinary and protected calls.
// Rules: P21 §§9–10,23–26; types.md §25(7),(10–11); MD-066 §§2–3.
func TestDecimalConstantConversionInfrastructure(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		for _, test := range []struct{ expression, want string }{
			{"int(1.5m)", "PrecisionLoss"},
			{"int(-1.5m)", "PrecisionLoss"},
			{"int(1e30m)", "OutOfRange"},
			{"int(1e2147483647m)", "OutOfRange"},
			{"int(1e-2147483647m)", "PrecisionLoss"},
			{"uint(-1e-2147483647m)", "OutOfRange"},
			{"float32(0.1m)", "PrecisionLoss"},
			{"float32(0.1)", ""},
			{"float32(0.5m)", ""},
			{"int(2.00m)", ""},
			{"int(0e2147483647m)", ""},
			{"decimal128(1.25m)", ""},
		} {
			for _, protected := range []bool{false, true} {
				// A proven exact conversion need not admit a superfluous try;
				// protected variants specifically test mandatory constant errors.
				if protected && test.want == "" {
					continue
				}
				t.Run(fmt.Sprintf("%d/%s/try=%t", width, test.expression, protected), func(t *testing.T) {
					value := test.expression
					if protected {
						value = "try " + value + " { Err(_) => return }"
					}
					source := roundingPrelude + "\nfn Use() void { let converted := " + value + "\n discard converted\n}\n"
					p := parser.New(lexer.NewWithFile(source, "decimal_convert.sec"))
					program := p.ParseProgram()
					if len(p.Errors()) != 0 {
						t.Fatal(p.Errors())
					}
					a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
					errors := a.Analyze(program)
					if test.want == "" {
						if len(errors) != 0 {
							t.Fatal(errors)
						}
					} else {
						found := false
						for _, err := range errors {
							found = found || strings.Contains(err.Message, "ConversionError."+test.want)
						}
						if !found {
							t.Fatalf("missing %s: %v", test.want, errors)
						}
						if len(a.checkedConversions) != 0 || len(a.resolvedNumericConversionPlans) != 0 {
							t.Fatal("invalid constant acquired runtime conversion facts")
						}
					}
				})
			}
		}
	}
}

// TestDecimalRoundedConstantInfrastructure checks constant plans at both target
// widths: extreme scales stay bounded and unit coordinates transform before
// exactly one rounding, including immutable decimal quantity bindings.
// Rules: P21 §§23–26; units.md — "Explicit rounding"; MD-066 §§2–3.
func TestDecimalRoundedConstantInfrastructure(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		for _, test := range []struct{ expression, want string }{
			{"int(1e-2147483647m, RoundingMode.Ceil)", "1"},
			{"int(-1e-2147483647m, RoundingMode.Floor)", "-1"},
			{"int(1e-2147483647m, RoundingMode.NearestEven)", "0"},
			{"int(-1e-2147483647m, RoundingMode.TowardZero)", "0"},
			{"uint(-1e-2147483647m, RoundingMode.Ceil)", "0"},
			{"uint(-1e-2147483647m, RoundingMode.Floor)", "error"},
			{"int<Hz>(89.9m<rpm>, RoundingMode.NearestEven)", "1"},
			{"int<Hz>(-89.9m<rpm>, RoundingMode.NearestEven)", "-1"},
			{"int(1e2147483647m, RoundingMode.Floor)", "error"},
			{"int(-1e2147483647m, RoundingMode.Ceil)", "error"},
		} {
			t.Run(fmt.Sprintf("%d/%s", width, test.expression), func(t *testing.T) {
				source := roundingPrelude + "\nfn Use() void { let converted := " + test.expression + "\n discard converted\n}\n"
				p := parser.New(lexer.NewWithFile(source, "rounded_decimal.sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
				errors := a.Analyze(program)
				if test.want == "error" {
					if len(errors) == 0 || len(a.roundedConversions) != 0 {
						t.Fatalf("missing constant rejection: %v", errors)
					}
					return
				}
				if len(errors) != 0 {
					t.Fatal(errors)
				}
				if len(a.roundedConversions) != 1 {
					t.Fatal("missing rounding plan")
				}
				for _, plan := range a.roundedConversions {
					if plan.Checked || plan.Constant == nil || plan.Constant.String() != test.want {
						t.Fatalf("got %+v want %s", plan, test.want)
					}
				}
			})
		}
	}
	_, plans, errors := roundedConversionValues(t, `
fn Use() void {
    let source := 1e-2147483647m<rpm>
    let converted := int<Hz>(source, RoundingMode.Ceil)
    discard converted
}
`)
	if len(errors) != 0 || plans["converted"].Constant == nil || plans["converted"].Constant.String() != "1" {
		t.Fatalf("bound quantity: %v, %+v", errors, plans)
	}
}

// TestDecimalRoundingBoundaryOracle compares the bounded symbolic shortcut with
// ordinary arbitrary-precision rationals at manageable scales above its cutoff,
// including ties, negative factors and offsets. Extreme scales use the same
// proof without ever constructing their enormous power of ten.
// Rules: units.md — "Explicit rounding"; types.md §25; MD-066 §3(7).
func TestDecimalRoundingBoundaryOracle(t *testing.T) {
	modes := []string{"NearestEven", "NearestAwayFromZero", "TowardZero", "AwayFromZero", "Ceil", "Floor"}
	low, high := big.NewInt(-128), big.NewInt(127)
	for _, coefficient := range []int64{-3, 0, 3} {
		for _, factor := range []*big.Rat{big.NewRat(-3, 7), big.NewRat(2, 3)} {
			for _, offset := range []*big.Rat{big.NewRat(-3, 2), big.NewRat(0, 1), big.NewRat(1, 2), big.NewRat(4, 3)} {
				for _, mode := range modes {
					value := DecimalValue{Coefficient: big.NewInt(coefficient), Scale: 4097}
					power := new(big.Int).Exp(big.NewInt(10), big.NewInt(4097), nil)
					exact := new(big.Rat).Add(new(big.Rat).Mul(new(big.Rat).SetFrac(big.NewInt(coefficient), power), factor), offset)
					want, _ := roundRat(exact, mode)
					got, known, outside := roundedDecimalConstant(value, factor, offset, mode, low, high)
					if !known || outside || got.Cmp(want) != 0 {
						t.Fatalf("%d * %s + %s %s: %v/%t/%t want %s", coefficient, factor, offset, mode, got, known, outside, want)
					}
					value.Scale = math.MaxInt32
					got, known, outside = roundedDecimalConstant(value, factor, offset, mode, low, high)
					if !known || outside || got.Cmp(want) != 0 {
						t.Fatal("extreme scale changed rounding")
					}
				}
			}
		}
	}
}

// TestDecimalConversionIntegerWidths exercises exact and failing m values for
// every active integer carrier, plus large integer results exceeding int64.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§9,23;
// rules/types/types.md — §25(7),(10–11).
func TestDecimalConversionIntegerWidths(t *testing.T) {
	for _, width := range []uint16{0, 32, 64} {
		for _, target := range []string{"int", "uint", "byte", "int8", "int16", "int32", "int64", "int128", "int256", "uint8", "uint16", "uint32", "uint64", "uint128", "uint256"} {
			for _, value := range []string{"1m", "1e2147483647m", "1e-2147483647m"} {
				source := "module main\nfn Use() void { let converted := " + target + "(" + value + ")\n discard converted\n}"
				p := parser.New(lexer.New(source))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
				errors := a.Analyze(program)
				if (len(errors) == 0) != (value == "1m") {
					t.Fatalf("width %d %s(%s): %v", width, target, value, errors)
				}
			}
		}
	}
	for _, source := range []string{
		"int256(1e76m)", "uint256(1e77m)",
	} {
		p := parser.New(lexer.New("module main\nfn Use() void { let value := " + source + "\n discard value\n}"))
		a := NewAnalyzer()
		if errors := a.Analyze(p.ParseProgram()); len(errors) != 0 {
			t.Fatalf("%s: %v", source, errors)
		}
	}
}

// TestRoundedDecimalInvalidScaleDoesNotExpand requires literal diagnostics
// before any unbounded rational materialization, even through the rounding path.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§7–8,23;
// MD-066 §§2,3(7); rules/types/types.md — §25.
func TestRoundedDecimalInvalidScaleDoesNotExpand(t *testing.T) {
	for _, value := range []string{"1e2147483648m", "1e-2147483648m", "1e1099511627777m"} {
		p := parser.New(lexer.New(roundingPrelude + "\nfn Use() void { let value := int(" + value + ", RoundingMode.Ceil)\n discard value\n}"))
		a := NewAnalyzer()
		if errors := a.Analyze(p.ParseProgram()); len(errors) == 0 {
			t.Fatal("invalid decimal accepted", value)
		}
	}
}
