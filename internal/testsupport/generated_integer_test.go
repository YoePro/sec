package testsupport

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

// TestGeneratedIntegerReplay verifies exact seed/index replay, bounded generation,
// distinct transformations and independent expected outcomes over a fixed corpus.
// Rules: rules/compiler/compiler_testing.md §§32,40,43,53–54.
func TestGeneratedIntegerReplay(t *testing.T) {
	for _, seed := range []int64{0, 1, -1, 20261207} {
		cases, err := GenerateIntegerCases(seed, 64)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := GenerateIntegerCases(seed, 64)
		if err != nil || !reflect.DeepEqual(cases, replay) {
			t.Fatal("non-deterministic generator", err)
		}
		for index, c := range cases {
			variants, err := c.Variants()
			if err != nil {
				t.Fatal(c.ID, err)
			}
			if len(variants) != 4 {
				t.Fatal("missing transformation")
			}
			for _, v := range variants {
				if !strings.HasPrefix(v.ID, c.ID+"/") || v.Expected != variants[0].Expected {
					t.Fatal("lost case oracle", v)
				}
			}
			if variants[0].Source == variants[2].Source || variants[0].Source == variants[3].Source {
				t.Fatal("vacuous neutral/rename transformation")
			}
			prefix, _ := GenerateIntegerCases(seed, index+1)
			if !reflect.DeepEqual(c, prefix[index]) {
				t.Fatal("case index not replayable")
			}
		}
	}
	for _, count := range []int{-1, 0, 65} {
		if cases, err := GenerateIntegerCases(0, count); err == nil || cases != nil {
			t.Fatal("invalid generator budget accepted")
		}
	}
}

// TestGeneratedIntegerIndependentOracle uses hand-authored boundary answers and
// rejects wrapped intermediate arithmetic, malformed operators, cycles and depth
// exhaustion. Equality of final wrapped values must not certify valid source.
// Rules: rules/compiler/compiler_testing.md §§32(5)–(6),53–54;
// rules/foundations/operators.md §§18–21.
func TestGeneratedIntegerIndependentOracle(t *testing.T) {
	literal := func(v int32) *generatedIntegerExpr { return &generatedIntegerExpr{op: "literal", value: v} }
	binary := func(op string, a, b *generatedIntegerExpr) *generatedIntegerExpr {
		return &generatedIntegerExpr{op: op, left: a, right: b}
	}
	for _, c := range []struct {
		expr *generatedIntegerExpr
		want int32
	}{
		{binary("+", literal(math.MaxInt32), literal(0)), math.MaxInt32},
		{binary("-", literal(math.MinInt32), literal(0)), math.MinInt32},
		{binary("-", literal(9), literal(4)), 5},
		{binary("*", literal(-7), literal(6)), -42},
		{binary("+", &generatedIntegerExpr{op: "left"}, &generatedIntegerExpr{op: "right"}), -2},
	} {
		got, err := verifyGeneratedInteger(c.expr, [2]int32{3, -5})
		if err != nil || got != c.want {
			t.Fatal("independent oracle", got, err, c.want)
		}
		variants, err := (GeneratedIntegerCase{ID: "boundary", expression: c.expr, Inputs: [2]int32{3, -5}}).Variants()
		if err != nil || len(variants) != 4 {
			t.Fatal("valid extreme rejected by transformation", err)
		}
	}
	cycle := binary("+", nil, literal(0))
	cycle.left = cycle
	invalid := []*generatedIntegerExpr{
		nil, cycle, {op: "call"}, {op: "other-slot"}, binary("+", nil, literal(0)),
		{op: "literal", left: literal(1)},
		binary("+", literal(math.MaxInt32), literal(1)),
		binary("-", literal(math.MinInt32), literal(1)),
		binary("*", literal(math.MaxInt32), literal(2)),
		binary("-", binary("+", literal(math.MaxInt32), literal(1)), literal(1)),
	}
	for _, expr := range invalid {
		if _, err := verifyGeneratedInteger(expr, [2]int32{}); err == nil {
			t.Fatal("unverified expression admitted")
		}
		if variants, err := (GeneratedIntegerCase{expression: expr}).Variants(); err == nil || variants != nil {
			t.Fatal("invalid input transformed")
		}
	}
	// A plausible generator bug (commuting subtraction) must be caught by the
	// independent oracle: 9-4 and 4-9 have different answers, both representable.
	before, _ := verifyGeneratedInteger(binary("-", literal(9), literal(4)), [2]int32{})
	after, _ := verifyGeneratedInteger(binary("-", literal(4), literal(9)), [2]int32{})
	if before == after || before != 5 || after != -5 {
		t.Fatal("non-equivalent fault escaped oracle")
	}
}

// TestGeneratedIntegerPinnedReplay preserves v1 replay across generator changes
// with independently calculated answers for the five concrete native cases.
// Rules: rules/compiler/compiler_testing.md §§32,40,54.
func TestGeneratedIntegerPinnedReplay(t *testing.T) {
	cases, err := GenerateIntegerCases(20261207, 5)
	if err != nil {
		t.Fatal(err)
	}
	for index, want := range []int32{-32759, -925, -24, 12, 32803} {
		variants, err := cases[index].Variants()
		if err != nil {
			t.Fatal(err)
		}
		if variants[0].Expected != want {
			t.Fatalf("v1 case %d replay changed: got %d want %d", index, variants[0].Expected, want)
		}
	}
	variants, _ := cases[0].Variants()
	if !strings.Contains(variants[0].Source, "return (right + left)") {
		t.Fatal("v1 first expression changed")
	}
}
