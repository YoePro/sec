package sema

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// decimalLiteralPlanInitializers returns the initializer of every let in
// function F, keyed by binding name.
func decimalLiteralPlanInitializers(t *testing.T, analyzer *Analyzer, source string) map[string]ast.Expression {
	t.Helper()
	p := parser.New(lexer.NewWithFile(source, "plans.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	if errors := analyzer.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	values := map[string]ast.Expression{}
	for _, statement := range program.Statements {
		fn, ok := statement.(*ast.FunctionDeclaration)
		if !ok || fn.Name.Value != "F" {
			continue
		}
		for _, body := range fn.Body.Statements {
			if let, ok := body.(*ast.LetStatement); ok {
				values[let.Name.Value] = let.Value
			}
		}
	}
	return values
}

// TestDecimalLiteralPlans publishes immutable decimal literal plans: source
// lexeme, radix, exponent, sign, exact spelled value, the selected legal
// int32 scale and coefficient for the target width, the target and its
// representation (coefficient/scale widths, layout requirement and the
// plan-resolved carrier layout), and the source location.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 7–8, 25–27.
func TestDecimalLiteralPlans(t *testing.T) {
	const source = `module main
fn F() void {
	let fraction := 1.250e-3m
	let hex := 0x10m
	let negative := -2.50m
	let wide: decimal128 := 170141183460469231731687303715884105727m
	let tooWide: decimal128 := 1e30m
	let plain := 3
	discard fraction
	discard hex
	discard negative
	discard wide
	discard tooWide
	discard plain
}
`
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	analyzer := NewAnalyzerWithScalarPlan(plan)
	values := decimalLiteralPlanInitializers(t, analyzer, source)

	fraction, ok := analyzer.ResolvedDecimalLiteralPlanOf(values["fraction"])
	if !ok || fraction.Lexeme != "1.250e-3m" || fraction.Radix != 10 || fraction.Exponent != -3 || fraction.SpellingScale != 6 ||
		fraction.ExactCoefficient.String() != "1250" || fraction.Coefficient.String() != "1250" || fraction.Scale != 6 || fraction.Negative {
		t.Fatalf("fraction plan = %+v (ok %v)", fraction, ok)
	}
	if fraction.Location.File != "plans.sec" || fraction.Location.Line != 3 {
		t.Fatalf("fraction location = %+v", fraction.Location)
	}
	representation := fraction.Representation
	if representation.Kind != "decimal" || representation.CoefficientBits != 64 || representation.ScaleBits != 32 || representation.LayoutRequirement == "" {
		t.Fatalf("decimal representation = %+v", representation)
	}
	if representation.Layout == nil || !representation.Layout.Layout.Complete() || representation.Layout.Layout.SizeBytes.String() != "16" {
		t.Fatalf("decimal carrier layout = %+v", representation.Layout)
	}

	hex, ok := analyzer.ResolvedDecimalLiteralPlanOf(values["hex"])
	if !ok || hex.Radix != 16 || hex.Coefficient.String() != "16" || hex.Scale != 0 || hex.Exponent != 0 {
		t.Fatalf("hex plan = %+v (ok %v)", hex, ok)
	}

	negative, ok := analyzer.ResolvedDecimalLiteralPlanOf(values["negative"])
	if !ok || !negative.Negative || negative.Coefficient.String() != "-250" || negative.Scale != 2 || negative.Lexeme != "2.50m" {
		t.Fatalf("negative plan = %+v (ok %v)", negative, ok)
	}

	wide, ok := analyzer.ResolvedDecimalLiteralPlanOf(values["wide"])
	if !ok || wide.Representation.Kind != "decimal128" || wide.Representation.CoefficientBits != 128 ||
		wide.Coefficient.String() != "170141183460469231731687303715884105727" || wide.Scale != 0 {
		t.Fatalf("decimal128 plan = %+v (ok %v)", wide, ok)
	}
	// 10^30 fits 128 bits at scale 0, but the legal scale closest to the
	// spelling's -30 keeps coefficient 1.
	tooWide, ok := analyzer.ResolvedDecimalLiteralPlanOf(values["tooWide"])
	if !ok || tooWide.Coefficient.String() != "1" || tooWide.Scale != -30 {
		t.Fatalf("1e30m plan = %+v (ok %v)", tooWide, ok)
	}

	// Published big integers are copies: changing one leaves the next
	// query untouched.
	fraction.Coefficient.SetInt64(7)
	fraction.ExactCoefficient.SetInt64(7)
	again, _ := analyzer.ResolvedDecimalLiteralPlanOf(values["fraction"])
	if again.Coefficient.String() != "1250" || again.ExactCoefficient.String() != "1250" {
		t.Fatalf("plan shares mutable state: %+v", again)
	}

	// An integer-typed literal has no decimal plan of its own; its context
	// may still shape it to a decimal target.
	if _, ok := analyzer.ResolvedDecimalLiteralPlanOf(values["plain"]); ok {
		t.Fatal("integer literal published a decimal plan")
	}
	shaped, ok := analyzer.DecimalLiteralPlanFor(values["plain"], builtinType("decimal128"))
	if !ok || shaped.Representation.Kind != "decimal128" || shaped.Coefficient.String() != "3" || shaped.Scale != 0 {
		t.Fatalf("context-shaped plan = %+v (ok %v)", shaped, ok)
	}
	if _, ok := analyzer.DecimalLiteralPlanFor(values["plain"], builtinType("int")); ok {
		t.Fatal("non-decimal target published a decimal plan")
	}
}

// TestDecimalLiteralPlanRejectsUnrepresentableTarget reports no plan when the
// exact spelled value has no legal representation in the target width.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — § 8.
func TestDecimalLiteralPlanRejectsUnrepresentableTarget(t *testing.T) {
	analyzer := NewAnalyzer()
	values := decimalLiteralPlanInitializers(t, analyzer, "module main\nfn F() void {\n\tlet wide: decimal128 := 170141183460469231731687303715884105727m\n\tdiscard wide\n}\n")
	if _, ok := analyzer.DecimalLiteralPlanFor(values["wide"], builtinType("decimal")); ok {
		t.Fatal("a coefficient beyond 64 bits published a decimal plan")
	}
	plan, ok := analyzer.ResolvedDecimalLiteralPlanOf(values["wide"])
	if !ok || plan.Representation.Layout != nil {
		t.Fatalf("unplanned analyzer plan = %+v (ok %v); layout needs a selected plan", plan, ok)
	}
}
