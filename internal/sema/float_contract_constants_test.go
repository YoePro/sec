package sema

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// MD-150 § 7: associated constants of a constrained float are derived from
// its effective contracts. The correction's Offset table, inward rounding of
// unrepresentable and exclusive endpoints, intersected and inherited ranges,
// membership extrema, unit-bearing carriers, Epsilon availability, and the
// non-finite constants are each checked; an unavailable constant is a
// compile-time diagnostic naming the property and the restriction.
//
// Rules:
//   - rules/library/core-library.md — § 9.4(6)
//   - rules/corrections/applied/md150-float-core-members-correction-20261125-20261128.md — § 7(1)–(5)
func TestContractDerivedFloatConstants(t *testing.T) {
	for _, tc := range []struct {
		name, declarations, read string
		want                     float64
		bits                     int
	}{
		{"Offset.Min", "type Offset float64 range -100..50", "Offset.Min", -100, 64},
		{"Offset.Max", "type Offset float64 range -100..50", "Offset.Max", 50, 64},
		{"exclusive maximum steps below", "type Unit float64 range 0..<1", "Unit.Max", math.Nextafter(1, 0), 64},
		{"unrepresentable minimum rounds up", "type Tenth float32 range 0.1..0.3", "Tenth.Min", float64(float32(0.1)), 32},
		{"unrepresentable maximum rounds down", "type Tenth float32 range 0.1..0.3", "Tenth.Max", float64(math.Nextafter32(float32(0.3), 0)), 32},
		{"inherited ranges intersect", "type Offset float64 range -100..50\ntype Narrow Offset range 0..40", "Narrow.Max", 40, 64},
		{"inherited lower bound", "type Offset float64 range -100..50\ntype Narrow Offset range 0..40", "Narrow.Min", 0, 64},
		{"membership extrema", "type Step float64 in [1.5, -2.5, 0.25]", "Step.Min", -2.5, 64},
		{"finite only keeps carrier extrema", "type Finite float64 finite", "Finite.Max", math.MaxFloat64, 64},
		{"unit-bearing carrier", "unit m physical\nimpl <m> {\n    Dimension: [length^1]\n}\ntype Height float64<m> range 0..8848", "Height.Max", 8848, 64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			analyzer, errors := analyzeSourceWithAnalyzer(t, "module main\n\n"+tc.declarations+"\n\nfn Read() void {\n    let value := "+tc.read+"\n    discard value\n}\n")
			assertSemaErrors(t, errors, nil)
			var lexeme string
			for expr, value := range analyzer.floatContractConstants {
				if expr.String() == tc.read {
					lexeme = value.Lexeme
				}
			}
			if lexeme == "" {
				t.Fatalf("no derived constant recorded for %s", tc.read)
			}
			got, err := strconv.ParseFloat(lexeme, tc.bits)
			if err != nil || got != tc.want {
				t.Fatalf("%s = %s (%v), want %v", tc.read, lexeme, err, tc.want)
			}
		})
	}

	valid := []string{
		"type Offset float64 range -100..50\nfn Read() Offset {\n    return Offset.Epsilon\n}",
		"type Step float64 in [1.5, -2.5]\nfn Read() Step {\n    return Step.Max\n}",
	}
	for _, source := range valid {
		if errors := analyzeSourceRaw(t, "module main\n\n"+source+"\n"); len(errors) != 0 {
			t.Fatalf("available constant rejected: %v\n%s", errors, source)
		}
	}

	for _, tc := range []struct{ name, declarations, read, want string }{
		{"epsilon outside range", "type Large float64 range 1..2", "Large.Epsilon", "Large.Epsilon is unavailable: the carrier epsilon does not satisfy its contracts"},
		{"epsilon outside membership", "type Step float64 in [1.5, -2.5]", "Step.Epsilon", "Step.Epsilon is unavailable"},
		{"infinity under range", "type Offset float64 range -100..50", "Offset.Infinity", "Offset.Infinity is unavailable: a range or finite contract excludes non-finite values"},
		{"nan under finite", "type Finite float64 finite", "Finite.NaN", "Finite.NaN is unavailable"},
		{"negative infinity under membership", "type Step float64 in [1.5, -2.5]", "Step.NegativeInfinity", "Step.NegativeInfinity is unavailable: its membership set does not contain NegativeInfinity"},
		{"empty finite range", "type Tiny float32 range 0.1..<0.1", "Tiny.Min", "Tiny.Min is unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, "module main\n\n"+tc.declarations+"\n\nfn Read() void {\n    let value := "+tc.read+"\n    discard value\n}\n")
			joined := ""
			for _, err := range errors {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("missing %q in:\n%s", tc.want, joined)
			}
		})
	}
}

// The derived constants are compile-time values: a range bound written with
// them evaluates through semantic CTE to the same extrema.
// Rules: rules/library/core-library.md — § 9.4(6); rules/compiler/compile_time_evaluation.md.
func TestContractDerivedFloatConstantsInCompileTimeEvaluation(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzer(t, `module main

type Offset float64 range -100..50
type Inner float64 range Offset.Min..Offset.Max

fn Read() Inner {
    return Inner.Max
}
`)
	assertSemaErrors(t, errors, nil)
	inner := analyzer.types["Inner"]
	for _, contract := range inner.Contracts {
		if r, ok := contract.(RangeContract); ok {
			if r.ExactMin == nil || r.ExactMax == nil || r.ExactMin.RatString() != "-100" || r.ExactMax.RatString() != "50" {
				t.Fatalf("Inner range = %v..%v", r.ExactMin, r.ExactMax)
			}
			return
		}
	}
	t.Fatal("Inner has no range contract")
}
