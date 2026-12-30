package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// An unsuffixed literal argument of a numeric conversion is a literal of the
// target: valid ones need no try and record the target's carrier, invalid ones
// are compile-time errors that try does not rescue. Suffixed literals and typed
// values keep the checked conversion.
//
// Rules:
//   - rules/types/types.md — § 17.4(5)–(8)
//   - rules/mlir/packages/sec-mlir-dialect_package21.md — P21-16
func TestLiteralConversionArguments(t *testing.T) {
	const prelude = `module main
type Percent int8 range 0..100
type Ratio float32
type Money decimal128
type Half Percent even
fn Use(d: decimal) void { discard d }
fn F(d: decimal) void {
`
	for _, test := range []struct{ expression, carrier, want string }{
		{"float64(0.1)", "float64", ""},
		{"float64(-0.1)", "float64", ""},
		{"float32(+0.1)", "float32", ""},
		{"float32(16777217)", "float32", ""},
		{"Ratio(-0.1)", "float32", ""},
		{"decimal128(-0.1)", "decimal128", ""},
		{"Money(-0.1)", "decimal128", ""},
		{"int(3.0)", "int", ""},
		{"int(-3.0)", "int", ""},
		{"int32(1e3)", "int32", ""},
		{"int(0e500)", "int", ""},
		{"int8(-128)", "int8", ""},
		{"Percent(100)", "int8", ""},
		{"Percent(5e1)", "int8", ""},
		{"Half(50)", "int8", ""},

		{"int(1.5)", "", "value 1.5 is not an integer and cannot be represented as int"},
		{"int(-1.5)", "", "value -1.5 is not an integer"},
		{"Percent(1.5)", "", "cannot be represented as Percent"},
		{"int(1e-500)", "", "value 1e-500 is not an integer"},
		{"uint8(300)", "", "value 300 overflows uint8"},
		{"int8(-129)", "", "value -129 overflows int8"},
		{"int32(1e30)", "", "value 1e30 overflows int32"},
		{"int(1e500)", "", "value 1e500 overflows int"},
		{"uint(-1.0)", "", "value -1.0 overflows uint"},
		{"Half(5e0)", "", "violates even contract"},
		{"Percent(101)", "", "violates range contract Percent"},
		{"Percent(101.0)", "", "violates range contract Percent"},
		{"float32(-1e39)", "", "exceeds the finite range of float32"},
		{"try int(1.5) { Err(_) => 0 }", "", "value 1.5 is not an integer"},

		{"float64(0.5m)", "decimal", ""},
		{"float64(0.1m)", "", "fails with ConversionError.PrecisionLoss"},
		{"int(5g)", "float", ""},
		{"int(3.5g)", "", "fails with ConversionError.PrecisionLoss"},
		{"int(d)", "", "requires try"},
		{"float64(-d)", "", "requires try"},
	} {
		t.Run(test.expression, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			analyzer := NewAnalyzerWithScalarPlan(plan)
			errors := analyzer.Analyze(parser.New(lexer.New(prelude + "    let x := " + test.expression + "\n    discard x\n    Use(d)\n}\n")).Parse().Program)
			if test.want != "" {
				if len(errors) != 1 || !strings.Contains(errors[0].Message, test.want) {
					t.Fatalf("got %v, want one error with %q", errors, test.want)
				}
				return
			}
			if len(errors) != 0 {
				t.Fatalf("errors: %v", errors)
			}
			var argument ast.Expression
			for expression := range analyzer.expressionTypes {
				if call, ok := expression.(*ast.CallExpression); ok && len(call.Arguments) == 1 && callExpressionName(call) != "Use" {
					argument = call.Arguments[0]
				}
			}
			if typ := analyzer.expressionTypes[argument]; argument == nil || typ.Name != test.carrier {
				t.Fatalf("%v has type %s, want %s", argument, typ.Name, test.carrier)
			}
		})
	}
}
