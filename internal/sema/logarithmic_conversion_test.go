package sema

import (
	"math/big"
	"strconv"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

var logarithmicConversionUnits = `module main
enum RoundingMode {
    NearestEven
    NearestAwayFromZero
    TowardZero
    AwayFromZero
    Ceil
    Floor
}
unit W physical
impl <W> {
    Dimension: [mass^1, length^2, time^-3]
    Kind: UnitKind.Power
}
unit kW physical
impl <kW> {
    Dimension: [mass^1, length^2, time^-3]
    Kind: UnitKind.Power
    Scale: 1000
}
unit VAr physical
impl <VAr> {
    Dimension: [mass^1, length^2, time^-3]
    Kind: UnitKind.ReactivePower
}
unit back physical
impl <back> {
    Dimension: [mass^1, length^2, time^-3]
    Kind: UnitKind.Power
    Scale: -1
}
unit s physical
impl <s> {
    Dimension: [time^1]
    Kind: UnitKind.Time
}
unit at physical
impl <at> {
    Dimension: [mass^1, length^2, time^-3]
    Kind: UnitKind.Power
    Origin: UnitOrigin.Zero
}
unit one ratio
impl <one> { Dimension: [] }
unit percent ratio
impl <percent> {
    Dimension: []
    Scale: 1 / 100
}
` + logarithmicUnitDeclarations

var logarithmicUnitDeclarations = func() string {
	var source strings.Builder
	for _, unit := range [][4]string{
		{"dBm", "10", "10", "0.001<W>"}, {"dBW", "10", "10", "1<W>"}, {"wide", "10", "10", "decimal128<W>(0.001)"},
		{"half", "0.5", "10", "1<W>"}, {"down", "10", "-10", "1<W>"}, {"octave", "2", "1", "1<W>"},
		{"three", "10", "10", "3<W>"}, {"logs", "10", "10", "1<s>"}, {"unity", "10", "10", "1"},
		{"dB", "10", "10", ""}, {"bel", "10", "1", ""}, {"bits", "2", "1", ""}, {"nibbles", "16", "1", ""},
	} {
		source.WriteString("unit " + unit[0] + " ratio\nimpl <" + unit[0] + "> {\n    Dimension: []\n    Kind: UnitKind.Ratio\n    Transform: UnitTransform.Logarithmic\n    LogBase: " + unit[1] + "\n    LogFactor: " + unit[2] + "\n")
		if unit[3] != "" {
			source.WriteString("    Reference: " + unit[3] + "\n")
		}
		source.WriteString("}\n")
	}
	return source.String()
}()

// analyzeConversion analyzes one function body on a 64-bit plan.
func analyzeConversion(t *testing.T, parameters, body string) (*Analyzer, []Error) {
	t.Helper()
	analyzer := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: 64})
	p := parser.New(lexer.New(logarithmicConversionUnits + "fn Use(" + parameters + ") void {\n" + body + "\n}\n"))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	return analyzer, analyzer.Analyze(program)
}

func onlyExplicitUnitConversion(t *testing.T, analyzer *Analyzer) (ast.Expression, ExplicitUnitConversionPlan) {
	t.Helper()
	if len(analyzer.explicitUnitConversions) != 1 {
		t.Fatalf("want one explicit plan, got %d", len(analyzer.explicitUnitConversions))
	}
	for expr, plan := range analyzer.explicitUnitConversions {
		return expr, plan
	}
	return nil, ExplicitUnitConversionPlan{}
}

// TestLogarithmicConstantConversions checks exact constant results of every
// path. The oracle values are computed by hand from q = R*B^(l/F).
//
// Rules: rules/types/units.md — §§ 22.1(2)–(4), 22.3(1)–(5), 22.5(1)–(3);
// MD-048 conformance L01–L03, L05, L09, L10, L12, P01.
func TestLogarithmicConstantConversions(t *testing.T) {
	for _, tc := range []struct{ name, expression, want string }{
		{"L01 level to linear", "decimal<W>(30<dBm>)", "1"},
		{"L01 scaled linear target", "decimal<kW>(30<dBm>)", "1/1000"},
		{"L02 level to level", "decimal<dBW>(30<dBm>)", "0"},
		{"L02 inverse", "decimal<dBm>(0<dBW>)", "30"},
		{"L03 ratio to linear", "decimal<one>(20<dB>)", "100"},
		{"L03 ratio to scaled linear", "decimal<percent>(-20<dB>)", "1"},
		{"L05 wide reference carrier", "decimal<W>(30<wide>)", "1"},
		{"L05 same exact reference", "decimal<dBm>(17<wide>)", "17"},
		{"L09 base below one", "decimal<W>(-20<half>)", "4"},
		{"L09 base below one inverse", "decimal<half>(4<W>)", "-20"},
		{"L09 negative factor", "decimal<W>(-20<down>)", "100"},
		{"L09 negative factor inverse", "decimal<down>(100<W>)", "-20"},
		{"L10 negative coordinate", "decimal<W>(-30<dBW>)", "1/1000"},
		{"L12 no linear intermediate", "decimal<dBW>(100000000000<dBm>)", "99999999970"},
		{"linear to level", "decimal<dBm>(1<kW>)", "60"},
		{"negative scale", "decimal<dBW>(-10<back>)", "10"},
		{"negative scale target", "decimal<back>(10<dBW>)", "-10"},
		{"octaves", "decimal<octave>(8<W>)", "3"},
		{"fractional exponent", "decimal<octave>(0.125<W>)", "-3"},
		{"ratio to ratio", "decimal<bel>(25<dB>)", "5/2"},
		{"ratio base change", "decimal<nibbles>(6<bits>)", "3/2"},
		{"irrational slope at zero", "decimal<bits>(0<dB>)", "0"},
		{"explicit reference one", "decimal<one>(20<unity>)", "100"},
		{"integer carriers", "int32<W>(int32<dBW>(40))", "10000"},
		{"binary float carrier", "float64<W>(30.0<dBm>)", "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			analyzer, errors := analyzeConversion(t, "", "    let x := "+tc.expression+"\n    discard x")
			assertSemaErrors(t, errors, nil)
			for _, plan := range analyzer.explicitUnitConversions {
				if plan.Constant != nil && plan.Constant.RatString() == tc.want && len(plan.Failures) == 0 {
					return
				}
			}
			t.Fatalf("no plan with constant %s: %+v", tc.want, analyzer.explicitUnitConversions)
		})
	}
}

// TestLogarithmicConversionDiagnostics checks the rejected relations, domain
// errors, inexact and out-of-range constants and their explanations.
//
// Rules: rules/types/units.md — §§ 22.1(4), 22.2(3)–(4), 22.3(1), 22.3(4),
// 22.3(6), 22.5(2), 22.5(11), 37(6); MD-048 conformance L07, L11, L13, L14, P03.
func TestLogarithmicConversionDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, parameters, body string
		want                   []string
	}{
		{"L07 other dimension", "", "discard decimal<logs>(1<dBm>)", []string{"<dBm> measures", "Reference 0.001<W>", "<logs> measures dimension [time^1]", "Kind UnitKind.Time"}},
		{"L07 other Kind", "", "discard decimal<dBm>(1<VAr>)", []string{"UnitKind.ReactivePower", "UnitKind.Power"}},
		{"L11 zero", "", "discard decimal<dBm>(0<W>)", []string{"is 0, which has no logarithm", "InvalidDomain", "Reference 0.001<W>"}},
		{"L11 negative under try", "", "let x := try decimal<dBm>(-1<W>) { Err(_) => return }\n discard x", []string{"InvalidDomain"}},
		{"L11 proven interval", "q: int32<W>", "if q <= 0 {\n let x := try decimal<dBm>(q) { Err(_) => return }\n discard x\n }", []string{"q holds -2147483648..0", "InvalidDomain"}},
		{"L13 ratio to level", "", "discard decimal<dBm>(1<dB>)", []string{"<dBm> is a level relative to Reference 0.001<W>", "<dB> is a ratio without Reference"}},
		{"L13 level to ratio", "", "discard decimal<dB>(1<unity>)", []string{"<unity> is a level relative to Reference 1", "<dB> is a ratio without Reference"}},
		{"L14 negative amplitude", "", "discard decimal<dB>(-2<one>)", []string{"a ratio", "InvalidDomain"}},
		{"P03 irrational", "", "discard decimal<dBW>(2<W>)", []string{"is about 3.010", "cannot represent it exactly", "PrecisionLoss"}},
		{"P03 irrational root", "", "discard decimal<W>(5<dBW>)", []string{"is about 3.16", "PrecisionLoss"}},
		{"integer range", "", "discard int8<W>(30<dBW>)", []string{"is 1000", "int8 cannot hold it", "OutOfRange"}},
		{"irrational range", "", "discard int8<W>(25<dBW>)", []string{"is about 316", "OutOfRange"}},
		{"float range", "", "discard float64<W>(4000.0<dBW>)", []string{"float64 cannot hold it", "OutOfRange"}},
		{"point source", "", "discard decimal<dBm>(1<at>)", []string{"<at> is a point with an origin"}},
		{"implicit stays rejected", "l: decimal<dBm>", "let x: decimal<dBW> := l\n discard x", []string{""}},
		{"runtime needs try", "q: decimal<W>", "discard decimal<dBm>(q)", []string{"InvalidDomain", "PrecisionLoss", "requires try"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errors := analyzeConversion(t, tc.parameters, tc.body)
			if len(errors) != 1 {
				t.Fatalf("want one error, got %+v", errors)
			}
			for _, part := range tc.want {
				if !strings.Contains(errors[0].Message, part) {
					t.Errorf("message %q misses %q", errors[0].Message, part)
				}
			}
			if strings.Contains(errors[0].Message, "specialized conversion operation") {
				t.Errorf("generic text for a supported relation: %q", errors[0].Message)
			}
		})
	}
}

// TestLogarithmicRuntimePlans checks which failures a runtime conversion can
// still have and that rational log-to-log relations are affine.
//
// Rules: rules/types/units.md — §§ 22.3(3)–(5), 22.5(11), 46.
func TestLogarithmicRuntimePlans(t *testing.T) {
	for _, tc := range []struct{ name, parameters, call, guard, transform, failures string }{
		{"L12 level to level", "v: decimal<dBm>", "decimal<dBW>(v)", "", "1 -30", ""},
		{"negative factor", "v: decimal<dBm>", "decimal<down>(v)", "", "-1 30", ""},
		{"ratio to ratio", "v: decimal<dB>", "decimal<bel>(v)", "", "1/10 0", ""},
		{"base change", "v: decimal<bits>", "decimal<nibbles>(v)", "", "1/4 0", ""},
		{"integer level in range", "v: int32<dBm>", "int64<dBW>(v)", "", "1 -30", ""},
		{"integer level out of range", "v: int32<dBm>", "int32<dBW>(v)", "", "1 -30", "OutOfRange"},
		{"guarded integer level", "v: int32<dBm>", "int32<dBW>(v)", "v >= 0", "1 -30", ""},
		{"irrational reference ratio", "v: decimal<dBm>", "decimal<three>(v)", "", "level-to-level", "PrecisionLoss"},
		{"irrational base", "v: decimal<dB>", "decimal<bits>(v)", "", "ratio-to-ratio", "PrecisionLoss"},
		{"linear to level", "v: decimal<W>", "decimal<dBm>(v)", "", "linear-to-logarithmic", "InvalidDomain PrecisionLoss"},
		{"float linear to level", "v: float64<W>", "float64<dBm>(v)", "", "linear-to-logarithmic", "NonFinite InvalidDomain OutOfRange PrecisionLoss"},
		{"positive integer to level", "v: uint32<W>", "decimal<dBm>(v)", "v > 0", "linear-to-logarithmic", "PrecisionLoss"},
		{"integer to level", "v: uint32<W>", "int16<dBm>(v)", "", "linear-to-logarithmic", "InvalidDomain PrecisionLoss"},
		{"level to linear", "v: int16<dBW>", "int32<W>(v)", "", "logarithmic-to-linear", "OutOfRange PrecisionLoss"},
		{"guarded level to linear", "v: int16<dBW>", "int32<W>(v)", "v >= 0 && v <= 90", "logarithmic-to-linear", "PrecisionLoss"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := "    let x := " + tc.call + "\n    discard x\n"
			if tc.failures != "" {
				line = "    let x := try " + tc.call + " { Err(_) => return }\n    discard x\n"
			}
			if tc.guard != "" {
				line = "    if " + tc.guard + " {\n" + line + "    }\n"
			}
			analyzer, errors := analyzeConversion(t, tc.parameters, line)
			assertSemaErrors(t, errors, nil)
			_, plan := onlyExplicitUnitConversion(t, analyzer)
			var failures []string
			for _, failure := range plan.Failures {
				failures = append(failures, string(failure))
			}
			transform := ""
			if plan.Logarithmic != nil {
				transform = string(plan.Logarithmic.Path)
			} else {
				transform = plan.Factor.RatString() + " " + plan.Offset.RatString()
			}
			if transform != tc.transform || strings.Join(failures, " ") != tc.failures {
				t.Fatalf("transform %q failures %q, want %q and %q", transform, failures, tc.transform, tc.failures)
			}
		})
	}
}

// TestRoundedLogarithmicConversions rounds the exact result once by the mode.
// 2 W is 3.0102... dBW; 5 dBW is 3.1622... W; 10^0.05 rounds from 1.1220.
//
// Rules: rules/types/units.md — §§ 22.5(2)–(3), 30(4)–(5); MD-048 conformance P02.
func TestRoundedLogarithmicConversions(t *testing.T) {
	for _, tc := range []struct{ expression, want string }{
		{"int32<dBW>(2<W>, RoundingMode.NearestEven)", "3"}, {"int32<dBW>(2<W>, RoundingMode.Ceil)", "4"},
		{"int32<dBW>(0.5<W>, RoundingMode.Floor)", "-4"}, {"int32<dBW>(0.5<W>, RoundingMode.TowardZero)", "-3"},
		{"int32<W>(5<dBW>, RoundingMode.AwayFromZero)", "4"}, {"int32<W>(5<dBW>, RoundingMode.Floor)", "3"},
		{"int32<W>(-1000000000000<dBW>, RoundingMode.Ceil)", "1"}, {"int32<W>(-1000000000000<dBW>, RoundingMode.NearestEven)", "0"},
		{"int32<dBW>(1<kW>, RoundingMode.Ceil)", "30"}, {"int32<dBW>(45<dBm>, RoundingMode.Ceil)", "15"},
	} {
		analyzer, errors := analyzeConversion(t, "", "    let x := "+tc.expression+"\n    discard x")
		assertSemaErrors(t, errors, nil)
		want, _ := new(big.Int).SetString(tc.want, 10)
		for _, plan := range analyzer.roundedConversions {
			if plan.Constant == nil || plan.Constant.Cmp(want) != 0 {
				t.Errorf("%s = %v, want %s", tc.expression, plan.Constant, tc.want)
			}
		}
	}
	_, errors := analyzeConversion(t, "", "    discard int8<W>(25<dBW>, RoundingMode.Floor)")
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "rounds to 316, which is outside int8<W>") {
		t.Errorf("rounded range: %+v", errors)
	}
	// A positive 16-bit power has a level that always fits: rounding leaves
	// no failure, so no try is needed.
	analyzer, errors := analyzeConversion(t, "q: uint16<W>", "    if q > 0 {\n        let x := int16<dBm>(q, RoundingMode.NearestEven)\n        discard x\n    }")
	assertSemaErrors(t, errors, nil)
	for _, plan := range analyzer.roundedConversions {
		if plan.Checked || plan.Logarithmic == nil {
			t.Errorf("proven rounded plan: %+v", plan)
		}
	}
}

// TestExplicitLinearUnitConversionsAreChecked covers explicit conversions
// without a logarithm: a scale that cannot be exact, a carrier too small and
// a carrier change of a quantity all need proof or try, and a constant is
// judged in the target coordinates.
//
// Rules: rules/types/units.md — §§ 29(1), 30(5), 46; rules/types/types.md — § 25(5).
func TestExplicitLinearUnitConversionsAreChecked(t *testing.T) {
	for _, tc := range []struct{ name, parameters, body, want string }{
		{"inexact constant", "", "discard int32<kW>(int32<W>(1500))", "PrecisionLoss"},
		{"exact constant", "", "let x := int8<kW>(int32<W>(3000))\n let y: int8<kW> := x\n discard y", ""},
		{"runtime inexact", "v: int32<W>", "discard int32<kW>(v)", "PrecisionLoss and requires try"},
		{"runtime range", "v: int32<kW>", "discard int32<W>(v)", "OutOfRange and requires try"},
		{"widened", "v: int32<kW>", "discard int64<W>(v)", ""},
		{"guarded", "v: int32<kW>", "if v >= 0 && v < 1000 {\n discard int32<W>(v)\n }", ""},
		{"narrowing carrier", "v: int32<W>", "discard int8(v)", "OutOfRange and requires try"},
		{"decimal to integer carrier", "v: decimal<W>", "discard int32(v)", "requires try"},
		{"new quantity from plain value", "v: int64", "discard int8<W>(v)", "OutOfRange and requires try"},
		{"finite decimal factor", "v: decimal<kW>", "discard decimal<W>(v)", ""},
		{"other Kind", "v: decimal<W>", "discard decimal<VAr>(v)", ""},
		{"same unit", "v: decimal<W>", "discard decimal<W>(v)", ""},
		{"wider decimal", "v: decimal<W>", "discard decimal128<W>(v)", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errors := analyzeConversion(t, tc.parameters, tc.body)
			if tc.want == "" {
				assertSemaErrors(t, errors, nil)
				return
			}
			if len(errors) != 1 || !strings.Contains(errors[0].Message, tc.want) {
				t.Fatalf("want one error with %q, got %+v", tc.want, errors)
			}
		})
	}
}

// TestConvertedConstantKeepsItsCoordinate guards the compile-time evaluators:
// a converted integer is the target coordinate, never the source digits.
//
// Rules: rules/types/units.md — § 22.5(1); rules/types/types.md — § 25(7).
func TestConvertedConstantKeepsItsCoordinate(t *testing.T) {
	_, errors := analyzeConversion(t, "", "    let watts := int32<W>(int32<kW>(200))\n    discard int8<W>(watts)")
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "200000") {
		t.Fatalf("converted constant: %+v", errors)
	}
}

// TestUnitMismatchNamesTheFailingCondition distinguishes dimension, role and
// origin of an affine or linear conversion and offers a correction.
//
// Rules: rules/types/units.md — §§ 37(1), 37(6); MD-048 conformance A04.
func TestUnitMismatchNamesTheFailingCondition(t *testing.T) {
	for _, tc := range []struct{ parameters, call, want string }{
		{"v: decimal<C>", "decimal<Z>(v)", "<C> has origin UnitOrigin.AbsoluteZero, but <Z> has origin UnitOrigin.Zero"},
		{"v: decimal<C>", "decimal<KD>(v)", "<C> is a point relative to UnitOrigin.AbsoluteZero, but <KD> is a difference or a free quantity"},
		{"v: decimal<KD>", "decimal<K>(v)", "<K> is a point relative to UnitOrigin.AbsoluteZero, but <KD> is a difference"},
		{"v: decimal<C>", "decimal<C^2>(v)", "measures dimension [thermodynamic_temperature^1], but <C^2> measures dimension [thermodynamic_temperature^2]"},
	} {
		errors := analyzeSource(t, affineConversionUnits+"fn Use("+tc.parameters+") void {\n    discard "+tc.call+"\n}\n")
		if len(errors) != 1 || !strings.Contains(errors[0].Message, tc.want) || errors[0].Help == "" {
			t.Errorf("%s: want %q, got %+v", tc.call, tc.want, errors)
		}
	}
}

// TestRoundedLogarithmicCarriers rounds the exact result once to a decimal, a
// fixed-scale decimal or a binary float. The expected digits come from an
// independent 80-digit evaluation.
//
// Rules: rules/types/units.md — §§ 22.5(1)–(3), 30(4)–(5); MD-048 conformance P02.
func TestRoundedLogarithmicCarriers(t *testing.T) {
	for _, tc := range []struct{ expression, want string }{
		{"decimal<dBW>(2<W>, RoundingMode.NearestEven)", "3010299956639811952e-18"},
		{"decimal<dBW>(2<W>, RoundingMode.Ceil)", "3010299956639811953e-18"},
		{"decimal<W>(5<dBW>, RoundingMode.NearestEven)", "3162277660168379332e-18"},
		{"decimal<W>(5<dBW>, RoundingMode.Floor)", "3162277660168379331e-18"},
		{"decimal<W>(20<dBW>, RoundingMode.Floor)", "100e0"},
		{"float64<dBW>(2<W>, RoundingMode.NearestEven)", "0x1.8151824c7587fp+01"},
		{"float64<W>(5<dBW>, RoundingMode.NearestEven)", "0x1.94c583ada5b53p+01"},
		{"float32<dBW>(2<W>, RoundingMode.NearestEven)", "0x1.815182p+01"},
		{"float32<dBW>(2<W>, RoundingMode.Ceil)", "0x1.815184p+01"},
		{"float64<W>(-1000000000000<dBW>, RoundingMode.NearestEven)", "0x0p+00"},
		{"float64<W>(-1000000000000<dBW>, RoundingMode.Ceil)", "0x0.0000000000001p-1022"},
		{"float64<dBm>(0.001<W>, RoundingMode.Floor)", "0x0p+00"},
	} {
		analyzer, errors := analyzeConversion(t, "", "    let x := "+tc.expression+"\n    discard x")
		assertSemaErrors(t, errors, nil)
		if len(analyzer.roundedConversions) != 1 {
			t.Errorf("%s: %d plans", tc.expression, len(analyzer.roundedConversions))
		}
		for _, plan := range analyzer.roundedConversions {
			got := "none"
			if plan.Decimal != nil {
				got = plan.Decimal.Coefficient.String() + "e" + big.NewInt(-int64(plan.Decimal.Scale)).String()
			} else if plan.Value != nil {
				value, exact := plan.Value.Float64()
				want, err := strconv.ParseFloat(tc.want, 64)
				if err != nil || !exact {
					t.Fatalf("%s: %v %v", tc.expression, err, exact)
				}
				if value == want {
					continue
				}
				got = strconv.FormatFloat(value, 'x', -1, 64)
			}
			if got != tc.want {
				t.Errorf("%s = %s, want %s", tc.expression, got, tc.want)
			}
		}
	}
	for _, tc := range []struct{ expression, want string }{
		{"float32<W>(400<dBW>, RoundingMode.Floor)", "rounds to a value outside float32<W>"},
		{"float64<W>(1000000000000<dBW>, RoundingMode.Floor)", "rounds to a value outside float64<W>"},
		{"decimal<W>(195<dBW>, RoundingMode.Floor)", "rounds to a value outside decimal<W>"},
		{"decimal<W>(-1000000000000<dBW>, RoundingMode.Ceil)", "cannot be evaluated at compile time"},
		{"decimal<dBW>(0<W>, RoundingMode.Ceil)", "has no logarithm"},
	} {
		_, errors := analyzeConversion(t, "", "    discard "+tc.expression)
		if len(errors) != 1 || !strings.Contains(errors[0].Message, tc.want) {
			t.Errorf("%s: want %q, got %+v", tc.expression, tc.want, errors)
		}
	}
	for _, tc := range []struct{ parameters, expression, want string }{
		{"q: uint16<W>", "decimal<dBW>(q, RoundingMode.Floor)", "InvalidDomain"},
		{"q: uint8<dBW>", "decimal<W>(q, RoundingMode.Floor)", "OutOfRange"},
		{"q: uint8<dBW>", "decimal128<W>(q, RoundingMode.Floor)", ""},
		{"q: int16<dBW>", "float64<W>(q, RoundingMode.Floor)", "OutOfRange"},
		{"q: int8<dBW>", "float32<W>(q, RoundingMode.Floor)", ""},
		{"q: float64<W>", "float64<dBW>(q, RoundingMode.Floor)", "requires try"},
	} {
		_, errors := analyzeConversion(t, tc.parameters, "    discard "+tc.expression)
		if tc.want == "" {
			assertSemaErrors(t, errors, nil)
		} else if len(errors) != 1 || !strings.Contains(errors[0].Message, tc.want) {
			t.Errorf("%s: want %q, got %+v", tc.expression, tc.want, errors)
		}
	}
}
