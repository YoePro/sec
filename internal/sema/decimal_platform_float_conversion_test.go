package sema

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Checked decimal ↔ plain float conversions report the canonical
// ConversionError variants (never a NumericConversionError or NotFinite) and
// resolve plain float to the selected plan's width: binary32 on a 32-bit
// plan, binary64 on a 64-bit plan (P21 stage 1).
//
// Rules:
//   - rules/mlir/normative-sync/sec_p20_p21_conversion_compatibility_package22.md — § 2
//   - rules/types/types.md — § 25.3(5)
//   - rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md — § 6
func TestCheckedDecimalPlatformFloatConversions(t *testing.T) {
	const source = `
module main

fn ToFloat(value: decimal) float {
	return float(value)
}

fn ToDecimal(value: float) decimal128 {
	return decimal128(value)
}

fn Protected(value: decimal, raw: float) Result[decimal, ConversionError] {
	let narrow: float := try float(value)
	discard narrow
	return Ok(try decimal(raw))
}
`
	want := []string{
		"converting decimal to float may fail with ConversionError.OutOfRange or ConversionError.PrecisionLoss and requires try at 5:9",
		"converting float to decimal128 may fail with ConversionError.NonFinite or ConversionError.PrecisionLoss and requires try at 9:9",
	}
	for _, plan := range []struct {
		name  string
		width uint16
	}{{"32-bit", 32}, {"64-bit", 64}} {
		t.Run(plan.name, func(t *testing.T) {
			p := parser.New(lexer.New(source))
			program := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}
			analyzer := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: plan.width})
			assertSemaErrors(t, analyzer.Analyze(program), want)
			var call *ast.CallExpression
			for _, statement := range program.Statements {
				if fn, ok := statement.(*ast.FunctionDeclaration); ok && fn.Name.Value == "ToFloat" && fn.Body != nil && len(fn.Body.Statements) == 1 {
					if ret, ok := fn.Body.Statements[0].(*ast.ReturnStatement); ok {
						call, _ = ret.Value.(*ast.CallExpression)
					}
				}
			}
			if call == nil {
				t.Fatal("no float(decimal) conversion found")
			}
			typ, resolved := analyzer.ResolvedTypeOf(call)
			if !resolved || typ.Kind != FloatType || typ.FloatBits != int(plan.width) {
				t.Fatalf("float(decimal) resolved to %+v under the %d-bit plan", typ, plan.width)
			}
		})
	}
}
