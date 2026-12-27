package sema

import "testing"

// The plan of a runtime conversion into a constrained named type lists the
// intrinsic carrier conversion and every contract in declaration order with
// its ContractKind and DeclarationIndex; the try channel is ConversionError;
// float membership is an exact bit-pattern predicate.
// Rules: rules/types/contracts.md — §§ 12, 13.1; rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–15.
func TestResolvedNamedContractConversionPlan(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `module main

type Small int8 range 1..<10 odd
type Ratio float64 range 0.0..<1.0
type Pick float64 in [0.5, 1.5]

fn ToSmall(x: int) Result[Small, ConversionError] {
    let s := try Small(x)
    return Ok(s)
}

fn ToRatio(x: float64) Result[Ratio, ConversionError] {
    let r := try Ratio(x)
    return Ok(r)
}

fn ToPick(x: float64) Result[Pick, ConversionError] {
    let p := try Pick(x)
    return Ok(p)
}
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	plans := map[string]ResolvedNamedContractConversion{}
	for call := range analyzer.resolvedNamedContractConversions {
		plan, ok := analyzer.ResolvedNamedContractConversionOf(call)
		if !ok {
			t.Fatal("recorded plan is not published")
		}
		plans[callExpressionName(call)] = plan
	}
	small, ok := plans["Small"]
	if !ok || small.Unavailable != "" || small.ErrorType.Name != "ConversionError" || small.Intrinsic == nil || small.Intrinsic.Exact {
		t.Fatalf("Small plan = %+v", small)
	}
	if len(small.Predicates) != 2 || small.Predicates[0].Kind != "Range" || small.Predicates[0].DeclarationIndex != 0 ||
		!small.Predicates[0].Exclusive || small.Predicates[0].Min.Int64() != 1 || small.Predicates[0].Max.Int64() != 10 ||
		small.Predicates[1].Kind != "Odd" || small.Predicates[1].DeclarationIndex != 1 {
		t.Fatalf("Small predicates = %+v", small.Predicates)
	}
	small.Predicates[0].Min.SetInt64(99)
	for call := range analyzer.resolvedNamedContractConversions {
		if callExpressionName(call) != "Small" {
			continue
		}
		if fresh, _ := analyzer.ResolvedNamedContractConversionOf(call); fresh.Predicates[0].Min.Int64() != 1 {
			t.Fatal("a published plan shares state with the analyzer")
		}
	}
	ratio, ok := plans["Ratio"]
	if !ok || ratio.Unavailable != "" || len(ratio.Predicates) != 1 || ratio.Predicates[0].FormatBits != 64 ||
		ratio.Predicates[0].MinBits == nil || *ratio.Predicates[0].MinBits != 0 ||
		ratio.Predicates[0].MaxBits == nil || *ratio.Predicates[0].MaxBits != 0x3FF0000000000000 || !ratio.Predicates[0].MaxStrict {
		t.Fatalf("Ratio plan = %+v", ratio)
	}
	// MD-150 § 4: float membership is an exact bit-pattern test; NaN is a
	// member only when the list names NaN.
	if pick, ok := plans["Pick"]; !ok || pick.Unavailable != "" || len(pick.Predicates) != 1 || pick.Predicates[0].Kind != "In" ||
		len(pick.Predicates[0].FloatValues) != 2 || pick.Predicates[0].FloatValues[0] != 0x3FE0000000000000 || pick.Predicates[0].FloatNaN {
		t.Fatalf("Pick plan = %+v", pick)
	}
}

// A constrained named fixed array: its extent decides length and notEmpty,
// so converting into it is not checked at run time and needs no try, while
// unique over more than one element is the single runtime predicate with its
// declaration index; a source of another array type has no plan.
// Rules: rules/types/contracts.md — §§ 9(4), 9(6)-(8), 12(1), 13.1.
func TestFixedArrayContractConversionPlan(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `module main

type Distinct int[3] notEmpty unique
type Some3 int[3] notEmpty minLen 2
type One int[1] unique

fn ToDistinct(v: int[3]) Result[Distinct, ConversionError] {
    let d := try Distinct(v)
    return Ok(d)
}

fn ToSome(v: int[3]) Some3 {
    return Some3(v)
}

fn ToOne(v: int[1]) One {
    return One(v)
}
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	plans := map[string]ResolvedNamedContractConversion{}
	for call := range analyzer.resolvedNamedContractConversions {
		plan, _ := analyzer.ResolvedNamedContractConversionOf(call)
		plans[callExpressionName(call)] = plan
	}
	distinct := plans["Distinct"]
	if distinct.Unavailable != "" || len(distinct.Predicates) != 1 || distinct.Predicates[0].Kind != "Unique" || distinct.Predicates[0].DeclarationIndex != 1 {
		t.Fatalf("Distinct plan = %+v", distinct)
	}
	for _, name := range []string{"Some3", "One"} {
		if plan, ok := plans[name]; !ok || plan.Unavailable != "" || len(plan.Predicates) != 0 {
			t.Fatalf("%s plan = %+v (recorded %v)", name, plan, ok)
		}
	}
}

// TestAggregateContractConversionPlans covers unique over elements that are not
// scalars and membership of a union without payloads: the first carries the
// element's own equality, the second the declared positions of its members.
// Rules: rules/types/contracts.md — §§ 7(5), 9(8), 13.1.
func TestAggregateContractConversionPlans(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `module main

type Point struct { X: int, Name: string }
type Points Point[2] unique
type Names string[2] unique
type Light union { Red
    Green
    Blue
}
type Safe Light in [Light.Blue, Light.Red]
type Pair int[2]
type Twin Pair
type Home Point

fn ToPoints(v: Point[2]) Points { return Points(v) }
fn ToNames(v: string[2]) Names { return Names(v) }
fn ToSafe(v: Light) Safe { return Safe(v) }
fn ToTwin(v: Pair) Twin { return Twin(v) }
fn ToHome(v: Point) Home { return Home(v) }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	plans := map[string]ResolvedNamedContractConversion{}
	for call := range analyzer.resolvedNamedContractConversions {
		plan, _ := analyzer.ResolvedNamedContractConversionOf(call)
		if plan.Unavailable != "" {
			t.Fatalf("%s is unavailable: %s", callExpressionName(call), plan.Unavailable)
		}
		plans[callExpressionName(call)] = plan
	}
	points, names, safe := plans["Points"].Predicates, plans["Names"].Predicates, plans["Safe"].Predicates
	if len(points) != 1 || points[0].Equality == nil || points[0].Equality.Nested == nil || len(points[0].Equality.Nested.Fields) != 2 {
		t.Fatalf("Points predicates = %+v", points)
	}
	if len(names) != 1 || names[0].Equality == nil || names[0].Equality.Leaf == nil || names[0].Equality.Leaf.Kind != ResolvedStringCompareEQ {
		t.Fatalf("Names predicates = %+v", names)
	}
	if len(safe) != 1 || safe[0].Kind != "In" || len(safe[0].Variants) != 2 || safe[0].Variants[0] != 2 || safe[0].Variants[1] != 0 {
		t.Fatalf("Safe predicates = %+v", safe)
	}
	if plan, ok := plans["Twin"]; !ok || len(plan.Predicates) != 0 {
		t.Fatalf("Twin plan = %+v (recorded %v)", plan, ok)
	}
	homes := 0
	for call := range analyzer.resolvedNamedConversions {
		if callExpressionName(call) == "Home" {
			homes++
		}
	}
	if homes != 1 {
		t.Fatalf("Home has %d identity conversions, want 1", homes)
	}
}
