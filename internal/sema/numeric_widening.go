package sema

import "fmt"

// fixedNumericWidths are the plain fixed-width numeric types that take part
// in mixed-width widening, by family and width in bits. The target-sized
// int, uint and float take their width from the CompilationPlan (MD-156).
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

// targetSizedNumericFamilies are the target-sized primitive numeric types,
// whose canonical width is the selected plan's (MD-014, MD-156).
var targetSizedNumericFamilies = map[string]string{"int": "signed", "uint": "unsigned", "float": "float"}

// explicitWidthNumericType names the canonical explicit-width member of a
// family at a width; decimal is the existing 64-bit-coefficient type.
// Rules: rules/foundations/operators.md — § 17(7).
func explicitWidthNumericType(family string, bits int) string {
	switch family {
	case "signed":
		return fmt.Sprintf("int%d", bits)
	case "unsigned":
		return fmt.Sprintf("uint%d", bits)
	case "float":
		return fmt.Sprintf("float%d", bits)
	case "decimal":
		if bits == 64 {
			return "decimal"
		}
		return fmt.Sprintf("decimal%d", bits)
	}
	return ""
}

// widenedNumericOperandType is the common operand type of a mixed-width
// arithmetic or comparison operator (owner decision 2026-11-28, MD-156): two
// plain operands of one numeric family and different type identities use the
// explicit-width member of that family at the greater resolved width. The
// target-sized int, uint and float resolve their width from the selected
// CompilationPlan; without a plan the selection is made only when it is the
// same on every supported width (32 and 64 bits), otherwise the operands stay
// an operand type error rather than a guessed width. It reports false for
// identical types, different families, named, unit-bearing or constrained
// operands and other operators.
// Rules: rules/foundations/operators.md — § 17(7)–(11); rules/types/types.md — §§ 10.3, 11.
func (a *Analyzer) widenedNumericOperandType(operator string, left, right Type) (Type, bool) {
	if !isArithmeticOperator(operator) && !isComparisonOperator(operator) {
		return Type{}, false
	}
	if left.Named || right.Named || left.Declared || right.Declared || !left.Dimension.IsZero() || !right.Dimension.IsZero() ||
		len(left.Contracts) > 0 || len(right.Contracts) > 0 || hasUnitSemantics(left) || hasUnitSemantics(right) || left.Name == right.Name {
		return Type{}, false
	}
	widths := []int{int(a.scalarPlanWidthBits)}
	if a.scalarPlanWidthBits == 0 {
		widths = []int{32, 64}
	}
	selected := ""
	for _, planBits := range widths {
		lFamily, lBits, lOK := numericWideningWidth(left.Name, planBits)
		rFamily, rBits, rOK := numericWideningWidth(right.Name, planBits)
		if !lOK || !rOK || lFamily != rFamily {
			return Type{}, false
		}
		name := explicitWidthNumericType(lFamily, max(lBits, rBits))
		if selected != "" && name != selected {
			return Type{}, false
		}
		selected = name
	}
	wide, ok := a.types[selected]
	if !ok {
		return Type{}, false
	}
	return wide, true
}

// numericWideningWidth is a widening-eligible type's family and resolved
// width on a plan of planBits.
// Rules: rules/foundations/operators.md — § 17(7); rules/types/types.md — § 11.
func numericWideningWidth(name string, planBits int) (string, int, bool) {
	if width, ok := fixedNumericWidths[name]; ok {
		return width.family, width.bits, true
	}
	if family, ok := targetSizedNumericFamilies[name]; ok {
		return family, planBits, true
	}
	return "", 0, false
}
