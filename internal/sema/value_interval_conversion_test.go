package sema

import (
	"testing"

	"sec/internal/ast"
)

// A conversion that stands without try because its argument is proven to fit
// carries that proof; where the interval is lost, try is required again.
// Rules: rules/types/types.md — § 25(5), (7), § 25.1.
func TestValueIntervalConversionCarriesItsProof(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `
module main

fn Lower(value: char) char {
    if value in 65t..90t {
        return char(int(value) | 0x20)
    }
    return value
}

fn Narrow(value: int) int8 {
    if value >= -5 && value <= 7 {
        return int8(value)
    }
    return 0
}
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	found := map[string]bool{}
	for call, conversion := range analyzer.resolvedIntegerConversions {
		callee, ok := call.Callee.(*ast.Identifier)
		if !ok || conversion.Proof.Basis != IntegerConversionValueInterval {
			continue
		}
		if !conversion.Exact {
			t.Errorf("%s: proven but not exact", callee.Value)
		}
		found[callee.Value+" "+conversion.Proof.SourceMin.String()+".."+conversion.Proof.SourceMax.String()] = true
	}
	if !found["int8 -5..7"] || len(found) != 2 {
		t.Errorf("value-interval proofs = %v, want int8 -5..7 and one char", found)
	}

	_, errors = analyzeSourceWithAnalyzerRaw(t, `
module main

fn Bump(value: ref mut int) void {
    *value = 900
}

fn Lost(input: int) int8 {
    let mut value := input
    if value in 0..100 {
        Bump(ref mut value)
        return int8(value)
    }
    return 0
}
`)
	if len(errors) != 1 {
		t.Errorf("a written argument must need try again, got %v", errors)
	}
}
