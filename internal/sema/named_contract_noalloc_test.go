package sema

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Contract predicates add no allocation requirement: the same canonical source
// is accepted under the selected noalloc profile on both target widths. Operand
// and naked-contract panic effects remain visible to the ordinary effect checker.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§14–17,22,33;
// rules/memory/allocation.md — §§24,29; rules/errors/panic.md — §21.
func TestNamedContractNoAllocProfiles(t *testing.T) {
	source := `module main
 type Positive int range 1..10
 @noAlloc
 fn Check(value: int) Positive { return Positive(value) }
 fn main() int { let value := Check(3)
 discard value
 return 0 }
 `
	for _, width := range []uint16{32, 64} {
		parsed := parser.New(lexer.NewWithFile(source, "contracts.sec")).Parse()
		if parsed.HasErrors {
			t.Fatal("fixture parse failure")
		}
		a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
		a.AssumeAllocationPolicy("noalloc")
		if errs := a.Analyze(parsed.Program); len(errs) != 0 {
			t.Fatalf("width=%d: %v", width, errs)
		}
	}
	for _, tc := range []struct{ name, source, id string }{
		{"unknown operand allocation", `module main
unsafe extern "C" fn Source() int
 type Positive int range 1..10
 @noAlloc
 fn Check() Result[Positive, ConversionError] { return Ok(try Positive(unsafe Source())) }
 `, diagnostics.NoAllocViolation},
		{"naked check panic", `module main
 type Positive int range 1..10
 @noPanic
 fn Check(v: int) Positive { return Positive(v) }
 `, diagnostics.NoPanicViolation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := analyzeSourceWithAnalyzerRaw(t, tc.source)
			found := false
			for _, err := range errs {
				if err.ID == tc.id && err.Help != "" {
					found = true
				}
			}
			if !found {
				t.Fatalf("operand/contract effect erased, want %s: %v", tc.id, errs)
			}
		})
	}
	// Regex still needs a decision/engine; neither target nor noalloc supplies it.
	_, errs := analyzeSourceWithAnalyzerRaw(t, `module main
 type Label string regex "a+"
 `)
	found := false
	for _, err := range errs {
		found = found || err.ID == diagnostics.RegexContractUnavailable
	}
	if !found {
		t.Fatalf("undefined regex admitted: %v", errs)
	}
}

// A runtime plan only supplies positive allocation evidence for represented
// primitive checks. Unknown equality/ownership/decimal plans remain unavailable;
// neither a profile nor @noAlloc grants those missing implementations.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§14–17,22;
// rules/memory/allocation.md — §§24,29.
func TestNamedContractAllocationBoundaries(t *testing.T) {
	integer := Type{Name: "int", Kind: IntType}
	text := Type{Name: "string", Kind: StringType}
	for _, tc := range []struct {
		name string
		plan ResolvedNamedContractConversion
		want bool
	}{
		{"integer", ResolvedNamedContractConversion{CarrierType: integer}, true},
		{"unresolved", ResolvedNamedContractConversion{CarrierType: integer, Unavailable: "unresolved bound"}, false},
		{"decimal", ResolvedNamedContractConversion{CarrierType: Type{Kind: DecimalType}}, false},
		{"decimal128", ResolvedNamedContractConversion{CarrierType: Type{Kind: DecimalType, Name: "decimal128"}}, false},
		{"owner", ResolvedNamedContractConversion{CarrierType: Type{Kind: ArrayType, Element: &integer}, Unavailable: "failure ownership"}, false},
		{"text equality", ResolvedNamedContractConversion{CarrierType: Type{Kind: ArrayType, Element: &text}, Predicates: []ResolvedContractPredicate{{Kind: "Unique"}}}, false},
		{"scalar equality", ResolvedNamedContractConversion{CarrierType: Type{Kind: ArrayType, Element: &integer}, Predicates: []ResolvedContractPredicate{{Kind: "Unique"}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewAnalyzer()
			call := &ast.CallExpression{}
			a.resolvedNamedContractConversions = map[*ast.CallExpression]ResolvedNamedContractConversion{call: tc.plan}
			if got := a.namedConversionAllocationCovered(call); got != tc.want {
				t.Fatalf("covered=%v want %v", got, tc.want)
			}
		})
	}
}
