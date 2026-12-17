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

// TestDetachedDecimalOperatorPlans verifies all operators and compound forms
// on both carriers under every analysis depth and portable scalar plan.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§16–20,26;
// rules/foundations/operators.md — Decimal arithmetic, Evaluation order.
func TestDetachedDecimalOperatorPlans(t *testing.T) {
	for _, width := range []uint16{0, 32, 64} {
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(fmt.Sprintf("%d/%s", width, depth), func(t *testing.T) {
				var source strings.Builder
				source.WriteString("module main\n")
				for _, carrier := range []string{"decimal", "decimal128"} {
					source.WriteString("fn F" + carrier + "(a: " + carrier + ", b: " + carrier + ") void {\n")
					for i, op := range []string{"+", "-", "*", "/", "%", "==", "!=", "<", "<=", ">", ">="} {
						fmt.Fprintf(&source, "let x%d := a %s b\ndiscard x%d\n", i, op, i)
					}
					source.WriteString("let positive := +a\nlet negative := -a\ndiscard positive\ndiscard negative\nlet mut update := a\n")
					for _, op := range []string{"+=", "-=", "*=", "/=", "%="} {
						source.WriteString("update " + op + " b\n")
					}
					source.WriteString("discard update\n}\n")
				}
				p := parser.New(lexer.NewWithFile(source.String(), "decimal_ops.sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithScalarPlanAndDepth(layout.ResolvedScalarPlan{PointerWidthBits: width}, depth)
				if errors := a.Analyze(program); len(errors) != 0 {
					t.Fatal(errors)
				}
				if len(a.resolvedDecimalOperatorPlans) != 36 {
					t.Fatalf("operator inventory %d", len(a.resolvedDecimalOperatorPlans))
				}
				for node := range a.resolvedDecimalOperatorPlans {
					plan, ok := a.ResolvedDecimalOperatorPlanOf(node)
					if !ok || plan.Location.File != "decimal_ops.sec" || plan.ResultCopy != CopyTrivial {
						t.Fatalf("missing provenance/copy: %+v", plan)
					}
					bits := 64
					if plan.Operands[0].Type.Name == "decimal128" {
						bits = 128
					}
					if plan.Representation.CoefficientBits != bits || plan.Representation.ScaleBits != 32 || plan.Representation.LayoutRequirement == "" {
						t.Fatal(plan.Representation)
					}
					if plan.Operands[0].Location.Column >= plan.Operands[len(plan.Operands)-1].Location.Column && len(plan.Operands) > 1 {
						t.Fatalf("operand order lost: %+v", plan.Operands)
					}
					for _, operand := range plan.Operands {
						if operand.Copy != CopyTrivial {
							t.Fatal(operand)
						}
					}
					comparison := strings.Contains(string(plan.Kind), "compare")
					positive := plan.Kind == ResolvedOperatorKind("decimal-unary-plus")
					if comparison || positive {
						if plan.RuntimeCheck || plan.Guard != "total" || plan.ErrorType.Kind != "" || len(plan.Effects) != 0 {
							t.Fatalf("total operator gained failure: %+v", plan)
						}
					} else if !plan.RuntimeCheck || plan.Guard != "runtime-check" || plan.ErrorType.Name != "ArithmeticError" || !reflect.DeepEqual(plan.Effects, []EffectKind{EffectMayPanicArithmetic}) {
						t.Fatalf("checked operator lost channel: %+v", plan)
					}
					if statement, compound := node.(*ast.AssignmentStatement); compound {
						if !plan.MutatesReceiver || len(plan.Operands) != 2 || statement.Operator == "=" {
							t.Fatal("compound plan", plan)
						}
					}
					before := cloneDecimalOperatorPlan(plan)
					plan.Operands[0].Type.Name = "changed"
					if len(plan.Semantics.PossibleFailures) > 0 {
						plan.Semantics.PossibleFailures[0] = "changed"
					}
					again, _ := a.ResolvedDecimalOperatorPlanOf(node)
					if !reflect.DeepEqual(before, again) {
						t.Fatal("query mutated recorded operator")
					}
				}
				a.Analyze(&ast.Program{})
				if len(a.resolvedDecimalOperatorPlans) != 0 {
					t.Fatal("old operators survived reanalysis")
				}
			})
		}
	}
}

// TestDetachedDecimalMemberPlans covers every compiler-known method/property,
// selected mode arguments, ordinary core call separation and Scale writes.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§21–26;
// rules/library/core-library.md — §§10.1–10.7.
func TestDetachedDecimalMemberPlans(t *testing.T) {
	for _, carrier := range []string{"decimal", "decimal128"} {
		t.Run(carrier, func(t *testing.T) {
			source := roundingPrelude + "\nfn F(value: " + carrier + ", other: " + carrier + ", mode: RoundingMode) Result[void, PrecisionError] {\n"
			for _, property := range []string{"Scale", "IsInteger", "IsZero", "IsPositive", "IsNegative", "Sign"} {
				source += "discard value." + property + "\n"
			}
			args := map[string]string{"Min": "other", "Max": "other", "Clamp": "value, other", "Rescale": "2", "RoundTo": "2, mode"}
			for _, method := range []string{"Normalize", "Floor", "Ceiling", "Truncate", "Round", "Min", "Max", "Abs", "Clamp", "Rescale", "RoundTo", "ToInt", "ToInt32", "ToInt64", "ToInt128", "ToFloat", "ToFloat32", "ToFloat64"} {
				source += "discard value." + method + "(" + args[method] + ")\n"
			}
			source += "discard value.ToInt(RoundingMode.Floor)\nlet mut changed := value\ntry changed.Scale = -2\ntry changed.Scale += 1\ndiscard changed\nreturn Ok()\n}\n"
			p := parser.New(lexer.NewWithFile(source, "decimal_members.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: 64})
			if errors := a.Analyze(program); len(errors) != 0 {
				t.Fatal(errors)
			}
			count := 0
			setter := false
			explicit := false
			for node := range a.resolvedDecimalMemberPlans {
				plan, ok := a.ResolvedDecimalMemberPlanOf(node)
				if !ok {
					t.Fatal("missing member")
				}
				count++
				if !strings.HasPrefix(plan.MemberID, "CKM-") || !plan.EffectsKnown || len(plan.Operands) == 0 || dereferenceType(plan.Operands[0].Type).Name != carrier || plan.Policy == "" {
					t.Fatalf("member facts: %+v", plan)
				}
				if plan.Name == "RoundTo" && (plan.RoundingArgument != 1 || plan.RoundingMode != "") {
					t.Fatalf("runtime mode mistaken for default: %+v", plan)
				}
				if plan.Name == "ToInt" && plan.RoundingArgument == 0 {
					explicit = true
					if plan.RoundingMode != "Floor" {
						t.Fatal(plan)
					}
				}
				if plan.Name == "Scale" && plan.MutatesReceiver {
					setter = true
					if plan.AssignmentOperator == "+=" && (plan.ScaleUpdate == nil || plan.ScaleUpdate.ResultType.Name != "int32" || !plan.ScaleUpdate.RuntimeCheck) {
						t.Fatalf("missing checked scale update: %+v", plan)
					}
					if !plan.Transactional || len(plan.Operands) != 2 || plan.ErrorType.Name != "PrecisionError" || plan.Operands[1].Integer == nil || (plan.AssignmentOperator == "=" && plan.Operands[1].Integer.String() != "-2") {
						t.Fatalf("setter facts: %+v", plan)
					}
				}
				before := cloneDecimalMemberPlan(plan)
				plan.Operands[0].Type.Name = "changed"
				plan.Effects = append(plan.Effects, EffectMayPanicExplicit)
				again, _ := a.ResolvedDecimalMemberPlanOf(node)
				if !reflect.DeepEqual(before, again) {
					t.Fatal("member snapshot leaked")
				}
			}
			if count != 27 || !setter || !explicit {
				t.Fatalf("member coverage %d setter=%t explicit=%t", count, setter, explicit)
			}
		})
	}
}

// TestDetachedDecimalConstantsAndContracts preserves scale-bearing results and
// nested nominal checks with no shared big integers in any public snapshot.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§24–27; MD-049 §12.
func TestDetachedDecimalConstantsAndContracts(t *testing.T) {
	source := `module main
 type Amount decimal scale 2 range 0..100
 fn F(value: Amount) void {
  let bound := 1.20m
  let saved := bound + 2m
  discard saved
  let exact := 1.50m * 2.0m
  let rounded := 1m / 3m
  let selected := value.Min(value)
  let checked := value.Floor()
  discard exact
  discard rounded
  discard selected
  discard checked
 }
 `
	a := NewAnalyzer()
	values := decimalLiteralPlanInitializers(t, a, source)
	saved, ok := a.ResolvedDecimalOperatorPlanOf(values["saved"])
	if !ok || saved.Operands[0].Decimal == nil || saved.Operands[0].Decimal.Coefficient.String() != "120" || saved.Operands[0].Decimal.Scale != 2 {
		t.Fatalf("binding evidence lost after scope exit: %+v", saved)
	}
	exact, ok := a.ResolvedDecimalOperatorPlanOf(values["exact"])
	if !ok || exact.Guard != "constant-success" || exact.Semantics.Constant == nil || exact.Semantics.Constant.Coefficient.String() != "3000" || exact.Semantics.Constant.Scale != 3 {
		t.Fatalf("exact %+v", exact)
	}
	before := cloneDecimalOperatorPlan(exact)
	exact.Semantics.Constant.Coefficient.SetInt64(9)
	exact.Operands[0].Decimal.Coefficient.SetInt64(9)
	again, _ := a.ResolvedDecimalOperatorPlanOf(values["exact"])
	if !reflect.DeepEqual(before, again) {
		t.Fatal("constant mutation leaked")
	}
	rounded, _ := a.ResolvedDecimalOperatorPlanOf(values["rounded"])
	if !rounded.Semantics.RoundsInexactQuotient || rounded.Semantics.Constant.Scale != 19 {
		t.Fatal(rounded)
	}
	selected, ok := a.ResolvedDecimalMemberPlanOf(values["selected"])
	if !ok || selected.FixedScale == nil || !selected.FixedScale.Selection || selected.ResultType.Name != "Amount" {
		t.Fatal(selected)
	}
	checked, ok := a.ResolvedDecimalMemberPlanOf(values["checked"])
	if !ok || checked.FixedScale == nil {
		t.Fatal(checked)
	}
	for _, operand := range checked.Operands {
		if len(operand.Type.Contracts) != 2 {
			t.Fatal("lost operand contracts")
		}
	}
	// Exercise deep copies of coefficient-grid checks even when this particular
	// interval also supplies a type-level proof for Floor.
	input := ResolvedDecimalMemberPlan{FixedScale: &FixedScaleMemberPlan{Checks: []FixedScaleDecimalCheck{{Low: big.NewInt(0), High: big.NewInt(100), Members: []*big.Int{big.NewInt(1)}}}}}
	copy := cloneDecimalMemberPlan(input)
	copy.FixedScale.Checks[0].High.SetInt64(9)
	copy.FixedScale.Checks[0].Members[0].SetInt64(9)
	if input.FixedScale.Checks[0].High.Int64() != 100 || input.FixedScale.Checks[0].Members[0].Int64() != 1 {
		t.Fatal("grid checks alias producer")
	}
	count := len(a.resolvedDecimalMemberPlans)
	if _, ok := a.ResolvedDecimalMemberPlanOf(&ast.Identifier{}); ok {
		t.Fatal("unknown query produced member")
	}
	if len(a.resolvedDecimalMemberPlans) != count {
		t.Fatal("query published member")
	}
	a.Analyze(&ast.Program{})
	if len(a.resolvedDecimalMemberPlans) != 0 {
		t.Fatal("old members survived analysis")
	}
}

// TestDetachedDecimalPlanInvalidation preserves failed/incomplete-source
// boundaries and prevents similarly named struct properties becoming decimals.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26;
// rules/library/core-library.md — §10.1; rules/compiler/compiler_known_members.md — Lookup order.
func TestDetachedDecimalPlanInvalidation(t *testing.T) {
	a := NewAnalyzer()
	values := decimalLiteralPlanInitializers(t, a, "module main\nfn F() void {let x := 1.2m + 2m\ndiscard x\n}")
	expression := values["x"].(*ast.InfixExpression)
	expression.Operator = "&&"
	a.inferExpression(expression)
	if _, ok := a.ResolvedDecimalOperatorPlanOf(expression); ok {
		t.Fatal("failed re-inference retained decimal operator")
	}
	for _, source := range []string{
		roundingPrelude + "\nfn F() Result[void, PrecisionError] {let mut x:=1m\ntry x.Scale = true\nreturn Ok()}",
		roundingPrelude + "\nfn F() Result[void, PrecisionError] {let x:=1m\ntry x.Scale = 2\nreturn Ok()}",
	} {
		p := parser.New(lexer.New(source))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzer()
		if errors := a.Analyze(program); len(errors) == 0 {
			t.Fatal("expected setter error")
		}
		if len(a.resolvedDecimalMemberPlans) != 0 {
			t.Fatal("invalid setter acquired member plan")
		}
	}
	var absent *Analyzer
	if _, ok := absent.ResolvedDecimalOperatorPlanOf(expression); ok {
		t.Fatal("nil analyzer produced operator")
	}
	if _, ok := absent.ResolvedDecimalMemberPlanOf(expression); ok {
		t.Fatal("nil analyzer produced member")
	}
	before := len(a.resolvedDecimalOperatorPlans)
	if _, ok := a.ResolvedDecimalOperatorPlanOf(&ast.IntegerLiteral{}); ok {
		t.Fatal("unresolved expression acquired plan")
	}
	if len(a.resolvedDecimalOperatorPlans) != before {
		t.Fatal("query published facts")
	}
}

// TestDetachedDecimalOrdinaryMemberPlan keeps an ordinary extension's selected
// declaration separate from compiler identities and unknown call-graph effects.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26;
// rules/compiler/compiler_known_members.md — Lookup order; rules/declarations/impl.md — Methods.
func TestDetachedDecimalOrdinaryMemberPlan(t *testing.T) {
	a := NewAnalyzer()
	values := decimalLiteralPlanInitializers(t, a, `module main
 type Amount decimal128
 impl Amount {
  fn Echo() Amount {return self}
 }
 fn F(value: Amount) void {
  let echoed := value.Echo()
  discard echoed
 }
 `)
	plan, ok := a.ResolvedDecimalMemberPlanOf(values["echoed"])
	if !ok || plan.MemberID != "" || plan.Name != "Echo" || plan.Declaration.Line == 0 || plan.EffectsKnown || plan.ResultType.Name != "Amount" {
		t.Fatalf("ordinary declaration confused with intrinsic: %+v", plan)
	}
}
