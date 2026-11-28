package sema

// fixedNumericWidths are the plain fixed-width numeric types that take part
// in mixed-width widening, by family and width in bits. The target-sized
// int, uint and float are absent until MD-156 is decided.
var fixedNumericWidths = map[string]struct {
	family string
	bits   int
}{
	"int8": {"signed", 8}, "int16": {"signed", 16}, "int32": {"signed", 32}, "int64": {"signed", 64},
	"int128": {"signed", 128}, "int256": {"signed", 256},
	"uint8": {"unsigned", 8}, "uint16": {"unsigned", 16}, "uint32": {"unsigned", 32}, "uint64": {"unsigned", 64},
	"uint128": {"unsigned", 128}, "uint256": {"unsigned", 256},
	"float32": {"float", 32}, "float64": {"float", 64},
	"decimal": {"decimal", 64}, "decimal128": {"decimal", 128},
}

// widenedNumericOperandType is the common operand type of a mixed-width
// arithmetic or comparison operator: two plain operands of one numeric
// family and different widths widen to the wider operand's type (owner
// decision 2026-11-28). It reports false for equal types, different families
// (signed/unsigned, integer/float/decimal), named, unit-bearing or
// constrained operands, target-sized types (MD-156) and other operators.
// Rules: rules/foundations/operators.md — § 17(7)–(11).
func widenedNumericOperandType(operator string, left, right Type) (Type, bool) {
	if !isArithmeticOperator(operator) && !isComparisonOperator(operator) {
		return Type{}, false
	}
	if left.Named || right.Named || left.Declared || right.Declared || !left.Dimension.IsZero() || !right.Dimension.IsZero() ||
		len(left.Contracts) > 0 || len(right.Contracts) > 0 || hasUnitSemantics(left) || hasUnitSemantics(right) {
		return Type{}, false
	}
	l, leftKnown := fixedNumericWidths[left.Name]
	r, rightKnown := fixedNumericWidths[right.Name]
	if !leftKnown || !rightKnown || l.family != r.family || l.bits == r.bits {
		return Type{}, false
	}
	if l.bits > r.bits {
		return left, true
	}
	return right, true
}
