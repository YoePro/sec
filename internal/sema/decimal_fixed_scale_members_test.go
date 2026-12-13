package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

func analyzeFixedScaleSource(t *testing.T, body string) []string {
	t.Helper()
	source := "module main\n\ntype Amount decimal scale 2 range 0m..1000m\n\n" + body + "\n\nfn main() int {\n    return 0\n}\n"
	p := parser.New(lexer.NewWithFile(source, "fixed.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	var messages []string
	for _, err := range NewAnalyzer().Analyze(program) {
		messages = append(messages, err.Error())
	}
	return messages
}

// MD-049 §§ 12(2), 12(6)–12(7), T43–T47: a fixed-scale named decimal keeps
// the Scale getter, has no Scale setter (with or without try, even for its
// own scale), and inherits Normalize (carrier), Rescale/RoundTo
// (Result[carrier, PrecisionError]) and the ToInt*/ToFloat* conversions;
// § 12(7): Floor/Ceiling/Truncate/Round/Min/Max return T, Abs and Clamp
// Result[T, ...], with arguments of exactly T.
func TestFixedScaleDecimalMembers(t *testing.T) {
	valid := `fn Scale(amount: Amount) int32 {
    return amount.Scale
}

fn Norm(amount: Amount) decimal {
    return amount.Normalize()
}

fn Res(amount: Amount) Result[decimal, PrecisionError] {
    return amount.Rescale(3)
}

fn Round(amount: Amount) Result[decimal, PrecisionError] {
    return amount.RoundTo(1)
}

fn Whole(amount: Amount) Result[int64, ConversionError] {
    return amount.ToInt64()
}

fn Down(amount: Amount) Amount {
    return amount.Floor()
}

fn Pick(amount: Amount, other: Amount) Amount {
    return amount.Max(other).Min(5.25m)
}

fn Bounded(amount: Amount) int32 {
    discard amount.Clamp(1m, 10m)
    discard amount.Abs()
    return 0
}`
	if errs := analyzeFixedScaleSource(t, valid); len(errs) != 0 {
		t.Fatal(errs)
	}
	for name, test := range map[string]struct{ body, want string }{
		"setter with try":        {"fn F(amount: Amount) Result[int32, PrecisionError] {\n    let mut copy := amount\n    try copy.Scale = 3\n    return Ok(0)\n}", "compiler-known property Scale of Amount is read-only"},
		"setter same scale":      {"fn F(amount: Amount) Result[int32, PrecisionError] {\n    let mut copy := amount\n    try copy.Scale = 2\n    return Ok(0)\n}", "compiler-known property Scale of Amount is read-only"},
		"setter without try":     {"fn F(amount: Amount) int32 {\n    let mut copy := amount\n    copy.Scale = 2\n    return 0\n}", "read-only"},
		"carrier is not T":       {"fn F(amount: Amount) Amount {\n    return amount.Normalize()\n}", "Amount"},
		"Floor is T not carrier": {"fn F(amount: Amount) decimal {\n    return amount.Floor()\n}", "Amount"},
		"Min needs exactly T":    {"fn F(amount: Amount, other: decimal) Amount {\n    return amount.Min(other)\n}", "must be Amount"},
	} {
		t.Run(name, func(t *testing.T) {
			errs := analyzeFixedScaleSource(t, test.body)
			if len(errs) == 0 || !strings.Contains(strings.Join(errs, "\n"), test.want) {
				t.Fatalf("errors %v, want one containing %q", errs, test.want)
			}
		})
	}
}

// MD-049 §§ 12(3)–12(4), 15(4), T41/T42: T op T is T; the plan carries the
// fixed scale S, never rounds a quotient, lists PrecisionExhausted (off the
// grid or beyond the coefficient) and DivisionByZero for / and %, and marks
// T's value contracts for checking. Constants are placed exactly on S.
// The deliberately off-grid static product is a compile-time error
// (static.md §§15–16); its retained operation plan still records the failure.
func TestFixedScaleDecimalOperatorPlans(t *testing.T) {
	source := `module main

type Amount decimal scale 2 range 0m..1000m

let Tiny: Amount := 0.01m
let Two: Amount := 2.00m
let Small := Tiny * Tiny
let Sum := Two + Two
let Exact := Two / Two

fn Divide(a: Amount, b: Amount) Amount {
    return a / b
}

fn main() int {
    return 0
}
`
	p := parser.New(lexer.NewWithFile(source, "fixed.sec"))
	program := p.ParseProgram()
	a := NewAnalyzer()
	if errs := a.Analyze(program); len(errs) != 1 || errs[0].ID != diagnostics.ValueViolatesContract || !strings.Contains(errs[0].Message, "static initializer for Small") {
		t.Fatalf("want the proven off-grid static initialization diagnostic: %v", errs)
	}
	plans := map[string]*ResolvedDecimalOperation{}
	for expr, resolved := range a.resolvedOperators {
		if resolved.Decimal != nil {
			plans[expr.String()] = resolved.Decimal
		}
	}
	check := func(spelling string) *ResolvedDecimalOperation {
		plan, ok := plans[spelling]
		if !ok || plan.FixedScale == nil || *plan.FixedScale != 2 || !plan.ContractChecked || plan.RoundsInexactQuotient {
			t.Fatalf("%s: plan %+v", spelling, plan)
		}
		return plan
	}
	if plan := check("(Tiny * Tiny)"); plan.ConstantFailure != "PrecisionExhausted" {
		t.Fatalf("0.01 * 0.01 = %+v, want PrecisionExhausted", plan)
	}
	if plan := check("(Two + Two)"); plan.Constant == nil || plan.Constant.Coefficient.Int64() != 400 || plan.Constant.Scale != 2 {
		t.Fatalf("2.00 + 2.00 = %+v, want (400, 2)", plan.Constant)
	}
	if plan := check("(Two / Two)"); plan.Constant == nil || plan.Constant.Coefficient.Int64() != 100 || plan.Constant.Scale != 2 {
		t.Fatalf("2.00 / 2.00 = %+v, want (100, 2)", plan.Constant)
	}
	if plan := check("(a / b)"); strings.Join(plan.PossibleFailures, ",") != "DivisionByZero,PrecisionExhausted" {
		t.Fatalf("a / b failures %v", plan.PossibleFailures)
	}
}

// MD-049 § 12(7), core-library.md § 10A(3): Min/Max/Clamp select an
// operand; integral roundings and Abs are statically proven only when the
// type-level contracts are closed under them, and otherwise carry the grid
// and contract checks of any T construction.
func TestFixedScaleDecimalMemberPlans(t *testing.T) {
	source := `module main

type Whole decimal scale 2 range 0m..1000m
type Partial decimal scale 2 range 0.50m..10.25m
type Symmetric decimal scale 2 range -5m..5m
type Lopsided decimal scale 2 range -8m..5m
type Coarse decimal scale -1 range 0m..1000m
type Open decimal scale 2

fn main() int {
    let w: Whole := 1.25m
    let p: Partial := 1.25m
    let s: Symmetric := 1.25m
    let l: Lopsided := 1.25m
    let c: Coarse := 20m
    let o: Open := 1.25m
    discard w.Floor()
    discard w.Round()
    discard p.Floor()
    discard p.Truncate()
    discard p.Min(p)
    discard s.Abs()
    discard l.Abs()
    discard c.Ceiling()
    discard o.Floor()
    discard o.Truncate()
    return 0
}
`
	p := parser.New(lexer.NewWithFile(source, "fixed.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	if errs := a.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	plans := map[string]FixedScaleMemberPlan{}
	for call, plan := range a.fixedScaleMemberPlans {
		plans[call.String()] = plan
	}
	for call := range a.fixedScaleMemberPlans {
		typ := a.expressionTypes[call]
		switch call.String() {
		case "s.Abs()", "l.Abs()":
			if typ.Kind != ResultType || len(typ.TypeArgs) != 2 || typ.TypeArgs[0].Name != map[string]string{"s.Abs()": "Symmetric", "l.Abs()": "Lopsided"}[call.String()] {
				t.Errorf("%s: type %s, want Result[T, OverflowError]", call.String(), typeDisplayName(typ))
			}
		case "w.Floor()":
			if typ.Name != "Whole" {
				t.Errorf("w.Floor(): type %s, want Whole", typeDisplayName(typ))
			}
		}
	}
	for spelling, want := range map[string]struct{ selection, proven bool }{
		"w.Floor()":    {false, true},
		"w.Round()":    {false, true},
		"p.Floor()":    {false, false},
		"p.Truncate()": {false, false},
		"p.Min(p)":     {true, true},
		"s.Abs()":      {false, true},
		"l.Abs()":      {false, false},
		"c.Ceiling()":  {false, true},
		"o.Floor()":    {false, false},
		"o.Truncate()": {false, true},
	} {
		plan, ok := plans[spelling]
		if !ok {
			t.Fatalf("no plan for %s in %v", spelling, plans)
		}
		if plan.Selection != want.selection || plan.Proven != want.proven || plan.Scale != map[bool]int32{true: -1, false: 2}[spelling == "c.Ceiling()"] {
			t.Errorf("%s: plan %+v, want selection=%v proven=%v", spelling, plan, want.selection, want.proven)
		}
		if !plan.Proven && (len(plan.Checks) == 0 && spelling != "o.Floor()" || plan.Unavailable != "") {
			t.Errorf("%s: unproven plan must carry its checks: %+v", spelling, plan)
		}
	}
}

// MD-049 § 15(4): a contract-bearing T op T inside try fails with
// ArithmeticError for intrinsic failures and ConversionError.Contract for a
// range violation, so propagation needs a channel accepting both; without
// try the violation is a ContractFailure panic source, with try it is not.
func TestFixedScaleDecimalContractFailureInsideTry(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, `
module main

type Amount decimal scale 2 range 0m..1000m
type Cents decimal scale 2

fn Plain(a: Amount, b: Amount) Amount {
    return a + b
}

fn Open(a: Cents, b: Cents) Result[Cents, ArithmeticError] {
    return Ok(try a + b)
}

fn Wide(a: Amount, b: Amount) Result[Amount, error] {
    return Ok(try a + b)
}

fn Arithmetic(a: Amount, b: Amount) Result[Amount, ArithmeticError] {
    return Ok(try a + b)
}

fn Conversion(a: Amount) Result[Amount, ConversionError] {
    return Ok(try -a)
}
`)
	joined := joinedSemaErrors(errs)
	if len(errs) != 2 ||
		!strings.Contains(joined, "bodyless try propagates ConversionError from (a + b)") ||
		!strings.Contains(joined, "bodyless try propagates ArithmeticError from (-a)") {
		t.Fatalf("errors = %s", joined)
	}
	graph := analyzer.CallGraph()
	plain := graph.EffectSummary(callGraphNodeIDByName(t, graph, "Plain"))
	contract := false
	for _, effect := range plain.DirectEffects {
		contract = contract || effect.Kind == EffectMayPanicContract
	}
	if !contract {
		t.Fatalf("Plain effects = %+v, want a contract panic source", plain)
	}
	for _, effect := range graph.EffectSummary(callGraphNodeIDByName(t, graph, "Wide")).DirectEffects {
		if effect.Kind == EffectMayPanicContract {
			t.Fatalf("Wide keeps a contract panic under try: %+v", effect)
		}
	}
}
