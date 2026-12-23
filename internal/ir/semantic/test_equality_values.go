package semantic

import "sec/internal/ast"

// TestValueKind is how the host renders one transported equality value.
type TestValueKind string

const (
	TestValueBool     TestValueKind = "bool"
	TestValueSigned   TestValueKind = "signed"
	TestValueUnsigned TestValueKind = "unsigned"
	TestValueFloat    TestValueKind = "float"
	TestValueChar     TestValueKind = "char"
	TestValueRune     TestValueKind = "rune"
	TestValueEnum     TestValueKind = "enum"
	// TestValueString values travel as texts, not as 64-bit patterns.
	TestValueString TestValueKind = "string"
)

// TestValueFormat describes the compared values an equality failure event
// carries (testing.md §§ 19.1-19.3): the event transports their raw bits and
// the host renders them by this format. Bits is the value width; TargetSize
// marks a target-sized integer whose width is the artifact's data layout.
// Enum names the integer-represented enum type whose cases render a value
// (Method.GET, § 19.3).
type TestValueFormat struct {
	Kind       TestValueKind
	Bits       uint16
	TargetSize bool
	Enum       TypeID
}

// testValueFormat reports the transport format of a compiler-known scalar
// type no wider than 64 bits; other types report no values and keep the
// § 19.4 fallback.
// Rules: rules/tooling/testing.md — §§ 19.2-19.4, 36.4.
func testValueFormat(module *Module, id TypeID) (TestValueFormat, bool) {
	for depth := 0; depth < 16; depth++ {
		typ, ok := module.Types.Lookup(id)
		if !ok {
			return TestValueFormat{}, false
		}
		switch typ.Kind {
		case TypeNamed:
			if typ.Underlying == 0 {
				return TestValueFormat{}, false
			}
			id = typ.Underlying
			continue
		case TypeString:
			return TestValueFormat{Kind: TestValueString}, typ.Name == "string"
		case TypeBool:
			return TestValueFormat{Kind: TestValueBool, Bits: 1}, true
		case TypeByte:
			return TestValueFormat{Kind: TestValueUnsigned, Bits: 8}, true
		case TypeChar:
			return TestValueFormat{Kind: TestValueChar, Bits: 8}, true
		case TypeRune:
			return TestValueFormat{Kind: TestValueRune, Bits: 32}, true
		case TypeInt, TypeUint:
			if !typ.TargetSize && (typ.BitWidth == 0 || typ.BitWidth > 64) {
				return TestValueFormat{}, false
			}
			kind := TestValueUnsigned
			if typ.Kind == TypeInt || typ.Signed {
				kind = TestValueSigned
			}
			return TestValueFormat{Kind: kind, Bits: typ.BitWidth, TargetSize: typ.TargetSize}, true
		case TypeFloat:
			if typ.BitWidth != 32 && typ.BitWidth != 64 {
				return TestValueFormat{}, false
			}
			return TestValueFormat{Kind: TestValueFloat, Bits: typ.BitWidth}, true
		case TypeEnum:
			for _, enum := range module.Enums {
				if enum.TypeID != id || enum.RepresentationKind != EnumRepresentationInteger {
					continue
				}
				underlying, ok := testValueFormat(module, enum.Underlying)
				if !ok || (underlying.Kind != TestValueSigned && underlying.Kind != TestValueUnsigned) {
					return TestValueFormat{}, false
				}
				return TestValueFormat{Kind: TestValueEnum, Bits: underlying.Bits, TargetSize: underlying.TargetSize, Enum: id}, true
			}
			return TestValueFormat{}, false
		}
		return TestValueFormat{}, false
	}
	return TestValueFormat{}, false
}

// equalityCapture records the operand values of the comparison an equality
// expectation builds, so its failure event can carry the values that single
// evaluation established (testing.md § 18.6).
type equalityCapture struct {
	comparison ast.Expression
	values     []builtValue
}

// captureEqualityOperands keeps the operands of the comparison being built
// for an equality expectation, after any widening to the common operand type.
// Rules: rules/tooling/testing.md — §§ 18.6, 19.1.
func (fb *functionBuilder) captureEqualityOperands(expr ast.Expression, left, right builtValue) {
	if fb.equality != nil && fb.equality.comparison == expr {
		fb.equality.values = []builtValue{left, right}
	}
}
