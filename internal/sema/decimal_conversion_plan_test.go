package sema

import (
	"fmt"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestResolvedDecimalConversionMatrix covers every currently valid primitive
// decimal pair, the wide integer families, planless/32/64 and analysis depths.
// Expectations come from carrier widths and the specified error table.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§9–10,23–26.
func TestResolvedDecimalConversionMatrix(t *testing.T) {
	integers := []string{"int", "int8", "int16", "int32", "int64", "int128", "int256", "uint", "byte", "uint8", "uint16", "uint32", "uint64", "uint128", "uint256"}
	for _, width := range []uint16{0, 32, 64} {
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(fmt.Sprintf("%d/%s", width, depth), func(t *testing.T) {
				type pair struct {
					source, target string
					failures       []ConversionFailureKind
				}
				var pairs []pair
				for _, decimal := range []string{"decimal", "decimal128"} {
					bits := 64
					if decimal == "decimal128" {
						bits = 128
					}
					for _, integer := range integers {
						failures := []ConversionFailureKind{ConversionFailurePrecisionLoss}
						integerBits := numericPlanExpectedBits(integer, width)
						if integer == "byte" {
							integerBits = 8
						}
						if integerBits == 0 {
							integerBits = 64
						}
						signed := strings.HasPrefix(integer, "int")
						if integerBits < bits || integerBits == bits && signed {
							failures = nil
						}
						pairs = append(pairs, pair{integer, decimal, failures}, pair{decimal, integer, []ConversionFailureKind{ConversionFailureOutOfRange, ConversionFailurePrecisionLoss}})
					}
					for _, floating := range []string{"float", "float32", "float64"} {
						pairs = append(pairs, pair{decimal, floating, []ConversionFailureKind{ConversionFailureOutOfRange, ConversionFailurePrecisionLoss}}, pair{floating, decimal, []ConversionFailureKind{ConversionFailureNonFinite, ConversionFailurePrecisionLoss}})
					}
					pairs = append(pairs, pair{decimal, "bool", nil})
				}
				pairs = append(pairs, pair{"decimal", "decimal", nil}, pair{"decimal128", "decimal128", nil}, pair{"decimal", "decimal128", nil}, pair{"decimal128", "decimal", []ConversionFailureKind{ConversionFailurePrecisionLoss}})
				var source strings.Builder
				source.WriteString("module main\n")
				for i, pair := range pairs {
					conversion := pair.target + "(value)"
					if len(pair.failures) > 0 {
						conversion = "try " + conversion + " { Err(_) => return }"
					}
					fmt.Fprintf(&source, "fn F%d(value: %s) void { let converted := %s\n discard converted\n}\n", i, pair.source, conversion)
				}
				p := parser.New(lexer.NewWithFile(source.String(), "decimal_plans.sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithScalarPlanAndDepth(layout.ResolvedScalarPlan{PointerWidthBits: width}, depth)
				if errors := a.Analyze(program); len(errors) != 0 {
					t.Fatal(errors)
				}
				for i, pair := range pairs {
					fn := program.Statements[i+1].(*ast.FunctionDeclaration)
					expr := fn.Body.Statements[0].(*ast.LetStatement).Value
					if protected, ok := expr.(*ast.TryExpression); ok {
						expr = protected.Expression
					}
					plan, ok := a.ResolvedDecimalConversionPlanOf(expr)
					if !ok || plan.SourceType.Name != pair.source || plan.TargetType.Name != pair.target || !reflect.DeepEqual(plan.Failures, pair.failures) || plan.RuntimeCheck != (len(pair.failures) > 0) || plan.ProvenExact != (len(pair.failures) == 0) || plan.Unavailable != "" {
						t.Fatalf("%s -> %s: %+v ok=%v expected %v", pair.source, pair.target, plan, ok, pair.failures)
					}
					if plan.PlanWidthBits != width || plan.Location.File != "decimal_plans.sec" || plan.ErrorType.Name != "ConversionError" || plan.ScalePolicy != "exact-or-fail" {
						t.Fatalf("missing provenance: %+v", plan)
					}
					if pair.source == "float" && plan.SourceBits != int(width) || pair.target == "float" && plan.TargetBits != int(width) {
						t.Fatalf("platform float format: %+v", plan)
					}
					repr := plan.SourceRepresentation
					if repr.Kind == "" {
						repr = plan.TargetRepresentation
					}
					if repr.CoefficientBits != 64 && repr.CoefficientBits != 128 || repr.ScaleBits != 32 || repr.LayoutRequirement == "" {
						t.Fatalf("representation: %+v", repr)
					}
				}
				if len(a.resolvedDecimalConversionPlans) != len(pairs) {
					t.Fatalf("plans %d, pairs %d", len(a.resolvedDecimalConversionPlans), len(pairs))
				}
				a.Analyze(&ast.Program{})
				if len(a.resolvedDecimalConversionPlans) != 0 {
					t.Fatal("plans survived reanalysis")
				}
			})
		}
	}
}

// TestResolvedDecimalConversionEvidence verifies compact exact values, canonical
// unit coordinates before rounding, source locations and immutable snapshots.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§10,24–26.
func TestResolvedDecimalConversionEvidence(t *testing.T) {
	source := roundingPrelude + `
 type Amount decimal scale 2 range 0..1000
 fn F() void {
  let exact := int256(1e76m)
  let compact := decimal128(1e-2147483647m)
  let rounded := int<Hz>(89.9m<rpm>, RoundingMode.NearestEven)
  let named := Amount(12.340m)
  let binary := decimal(float32(0.5))
  let unsuffixed := int(1.5, RoundingMode.NearestEven)
  discard exact
  discard compact
  discard rounded
  discard named
  discard binary
  discard unsuffixed
 }
 `
	a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: 64})
	values := decimalLiteralPlanInitializers(t, a, source)
	exact, ok := a.ResolvedDecimalConversionPlanOf(values["exact"])
	if !ok || !exact.ProvenExact || exact.DecimalConstant == nil || exact.Constant == nil || exact.Constant.Num().BitLen() < 250 {
		t.Fatalf("wide evidence %+v", exact)
	}
	compact, ok := a.ResolvedDecimalConversionPlanOf(values["compact"])
	if !ok || compact.DecimalConstant == nil || compact.DecimalConstant.Scale != 2147483647 || compact.Constant != nil || !compact.ProvenExact {
		t.Fatalf("compact %+v", compact)
	}
	rounded, ok := a.ResolvedDecimalConversionPlanOf(values["rounded"])
	if !ok || rounded.RoundingMode != "NearestEven" || rounded.Factor.Cmp(big.NewRat(1, 60)) != 0 || rounded.RoundedConstant.String() != "1" || rounded.DecimalConstant.Coefficient.String() != "899" || rounded.DecimalConstant.Scale != 1 || rounded.ScalePolicy != "exact-affine-then-one-rounding" {
		t.Fatalf("rounded %+v", rounded)
	}
	named, ok := a.ResolvedDecimalConversionPlanOf(values["named"])
	if !ok || named.TargetType.Name != "Amount" || len(named.TargetType.Contracts) != 2 || named.TargetDecimalConstant == nil || named.TargetDecimalConstant.Coefficient.String() != "1234" || named.TargetDecimalConstant.Scale != 2 {
		t.Fatalf("named %+v", named)
	}
	binary, ok := a.ResolvedDecimalConversionPlanOf(values["binary"])
	if !ok || binary.Constant == nil || binary.Constant.Cmp(big.NewRat(1, 2)) != 0 || !binary.ProvenExact || binary.SourceBits != 32 {
		t.Fatalf("exact binary source: %+v", binary)
	}
	unsuffixed, ok := a.ResolvedDecimalConversionPlanOf(values["unsuffixed"])
	if !ok || unsuffixed.RoundedConstant == nil || unsuffixed.RoundedConstant.String() != "2" {
		t.Fatalf("explicit rounding mistaken for literal shaping: %+v", unsuffixed)
	}
	for name, expr := range values {
		before, ok := a.ResolvedDecimalConversionPlanOf(expr)
		if !ok {
			t.Fatalf("no %s", name)
		}
		copy, _ := a.ResolvedDecimalConversionPlanOf(expr)
		copy.Factor.SetInt64(999)
		if copy.Constant != nil {
			copy.Constant.SetInt64(999)
		}
		if copy.DecimalConstant != nil {
			copy.DecimalConstant.Coefficient.SetInt64(999)
		}
		if copy.TargetDecimalConstant != nil {
			copy.TargetDecimalConstant.Coefficient.SetInt64(999)
		}
		if copy.RoundedConstant != nil {
			copy.RoundedConstant.SetInt64(999)
		}
		if len(copy.Checks) > 0 {
			copy.Checks[0] = "changed"
		}
		if copy.SourceType.Dimension.Base != nil {
			copy.SourceType.Dimension.Base["made-up"] = 99
		}
		if copy.SourceType.UnitSemantics.Scale != nil {
			copy.SourceType.UnitSemantics.Scale.SetInt64(99)
		}
		for _, c := range copy.TargetType.Contracts {
			if r, ok := c.(RangeContract); ok && r.ExactMax != nil {
				r.ExactMax.SetInt64(99)
			}
		}
		again, _ := a.ResolvedDecimalConversionPlanOf(expr)
		if !reflect.DeepEqual(before, again) {
			t.Fatalf("%s snapshot mutated stored plan", name)
		}
	}
	count := len(a.resolvedDecimalConversionPlans)
	for _, expr := range []ast.Expression{nil, &ast.CallExpression{}, &ast.Identifier{}} {
		if _, ok := a.ResolvedDecimalConversionPlanOf(expr); ok {
			t.Fatal("unresolved expression acquired plan")
		}
	}
	if count != len(a.resolvedDecimalConversionPlans) {
		t.Fatal("query published facts")
	}
	shapingAnalyzer := NewAnalyzer()
	shaped := decimalLiteralPlanInitializers(t, shapingAnalyzer, "module main\nfn F() void {let x := float32(0.1)\n discard x\n}")
	if _, ok := shapingAnalyzer.ResolvedDecimalConversionPlanOf(shaped["x"]); ok {
		t.Fatal("literal shaping acquired a typed decimal conversion guard")
	}
	planless := NewAnalyzer()
	platform := decimalLiteralPlanInitializers(t, planless, "module main\nfn F() void {let typed: float := 0.1\n let converted := try decimal(typed) {Err(_) => return}\n discard converted\n}")
	unknown, ok := planless.ResolvedDecimalConversionPlanOf(platform["converted"].(*ast.TryExpression).Expression)
	if !ok || unknown.Constant != nil || unknown.SourceBits != 0 || !unknown.RuntimeCheck {
		t.Fatalf("guessed a planless platform float value: %+v", unknown)
	}
	var absent *Analyzer
	if _, ok := absent.ResolvedDecimalConversionPlanOf(values["exact"]); ok {
		t.Fatal("nil analyzer published plan")
	}
}

// TestResolvedDecimalConversionInvalidation ensures failed re-inference cannot
// expose an older valid plan, including explicit mode and decimal literal errors.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26.
func TestResolvedDecimalConversionInvalidation(t *testing.T) {
	a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: 64})
	values := decimalLiteralPlanInitializers(t, a, "module main\nfn F() void {let x := int(2m)\n discard x\n}")
	call := values["x"].(*ast.CallExpression)
	if _, ok := a.ResolvedDecimalConversionPlanOf(call); !ok {
		t.Fatal("missing valid plan")
	}
	call.Arguments[0] = &ast.FloatLiteral{Token: lexer.Token{Lexeme: "1.5m"}}
	a.inferExpression(call)
	if _, ok := a.ResolvedDecimalConversionPlanOf(call); ok {
		t.Fatal("invalid re-inference retained valid plan")
	}
}

// TestResolvedDecimalConversionGuardBoundaries retains dynamic named and unit
// obligations without converting an unavailable producer into an exact proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§24–26.
func TestResolvedDecimalConversionGuardBoundaries(t *testing.T) {
	a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: 64})
	values := decimalLiteralPlanInitializers(t, a, roundingPrelude+`
 type Amount decimal scale 2 range 0..1000
 type Count int range 0..100
 fn F(value: decimal, speed: decimal<rpm>) void {
  let named := try Amount(value) {Err(_) => return}
  let rounded := try int<Hz>(speed, RoundingMode.Ceil) {Err(_) => return}
  let carrier := try float64(speed) {Err(_) => return}
  let changed := try decimal<Hz>(speed) {Err(_) => return}
  let count := try Count(value, RoundingMode.Ceil) {Err(_) => return}
  discard named
  discard rounded
  discard carrier
  discard changed
  discard count
 }
 `)
	namedExpr := values["named"].(*ast.TryExpression).Expression
	named, ok := a.ResolvedDecimalConversionPlanOf(namedExpr)
	if !ok || !named.RuntimeCheck || !named.ContractCheck || named.ProvenExact || named.Unavailable != "" || len(named.TargetType.Contracts) != 2 || named.Failures[len(named.Failures)-1] != ConversionFailureContract {
		t.Fatalf("contract bypass: %+v", named)
	}
	// MD-049 § 15(3): the runtime conversion places the value on the grid
	// (scale 2) and then checks the range contract.
	if plan, found := a.ResolvedNamedContractConversionOf(namedExpr.(*ast.CallExpression)); !found || plan.Unavailable != "" || plan.FixedScale == nil || *plan.FixedScale != 2 ||
		len(plan.DecimalChecks) != 1 || plan.DecimalChecks[0].Kind != "Range" {
		t.Fatalf("fixed-scale named conversion plan: %+v", plan)
	}
	roundedExpr := values["rounded"].(*ast.TryExpression).Expression
	rounded, ok := a.ResolvedDecimalConversionPlanOf(roundedExpr)
	if !ok || !rounded.RuntimeCheck || rounded.ProvenExact || rounded.Factor.Cmp(big.NewRat(1, 60)) != 0 || !reflect.DeepEqual(rounded.Failures, []ConversionFailureKind{ConversionFailureOutOfRange}) {
		t.Fatalf("dynamic rounded guard: %+v", rounded)
	}
	changed, ok := a.ResolvedDecimalConversionPlanOf(values["changed"].(*ast.TryExpression).Expression)
	if !ok || changed.Unavailable == "" || changed.ProvenExact || changed.Factor.Cmp(big.NewRat(1, 60)) != 0 {
		t.Fatalf("missing coordinate guard became exact: %+v", changed)
	}
	countExpr := values["count"].(*ast.TryExpression).Expression
	count, ok := a.ResolvedDecimalConversionPlanOf(countExpr)
	if !ok || !count.ContractCheck || count.ProvenExact || count.Unavailable == "" {
		t.Fatalf("rounded named contract bypass: %+v", count)
	}
	carrier, ok := a.ResolvedDecimalConversionPlanOf(values["carrier"].(*ast.TryExpression).Expression)
	if !ok || carrier.TargetType.Unit != carrier.SourceType.Unit || !carrier.TargetType.Dimension.Equal(carrier.SourceType.Dimension) {
		t.Fatalf("carrier erased units: %+v", carrier)
	}
}

// TestResolvedDecimalConversionRejectsInvalidAndLookalikeCalls ensures a
// source-invalid conversion or an ordinary decimal-returning function cannot
// obtain a successful conversion fact.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§23–26.
func TestResolvedDecimalConversionRejectsInvalidAndLookalikeCalls(t *testing.T) {
	for _, expression := range []string{"decimal(true)", "float32(0.1m)", "decimal(true, RoundingMode.Ceil)", "int(1m, 0)"} {
		p := parser.New(lexer.New(roundingPrelude + "\nfn F() void {let x := " + expression + "\n discard x\n}"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzer()
		if errors := a.Analyze(program); len(errors) == 0 {
			t.Fatalf("expected source diagnostic for %s", expression)
		}
		if len(a.resolvedDecimalConversionPlans) != 0 {
			t.Fatalf("%s acquired successful plans", expression)
		}
	}
	a := NewAnalyzer()
	values := decimalLiteralPlanInitializers(t, a, "module main\nfn Identity(value: decimal) decimal {return value}\nfn F() void {let x := Identity(1m)\n discard x\n}")
	if _, ok := a.ResolvedDecimalConversionPlanOf(values["x"]); ok {
		t.Fatal("ordinary callable acquired conversion plan")
	}
}
