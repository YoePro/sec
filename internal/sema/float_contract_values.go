package sema

import (
	"math"
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// checkFloatConstantContracts rejects a compile-time-known value that violates
// a contract of a constrained binary float. It evaluates the predicates of the
// runtime check in the carrier format, so a value the compiler rejects is
// exactly a value the runtime check would reject. Without a selected width the
// value must violate the contract in every width the target may choose.
// Rules: rules/types/contracts.md — §§ 12(1), 13(3);
// rules/types/types.md — "Context shaping", § 25(10).
func (a *Analyzer) checkFloatConstantContracts(typ Type, expr ast.Expression) bool {
	if typ.Kind != FloatType || !hasContracts(typ) || expr == nil {
		return false
	}
	if _, converted := a.UnitConversionPlanOf(expr); converted || hasUnitSemantics(typ) && !isUntypedNumericExpression(expr) {
		// The known coordinate belongs to another unit than the target.
		return false
	}
	widths := []uint16{32, 64}
	if typ.FloatBits == 32 || typ.FloatBits == 64 {
		widths = []uint16{uint16(typ.FloatBits)}
	} else if selected := a.ScalarPlanWidthBits(); selected != 0 {
		widths = []uint16{selected}
	}
	violated := -1
	for _, width := range widths {
		carrier := typ
		carrier.FloatBits, carrier.Contracts = int(width), nil
		value, known := a.floatConstantAtWidth(expr, carrier, width)
		if !known {
			return false
		}
		index := firstViolatedFloatContract(typ, value, width)
		if index < 0 {
			return false
		}
		if violated < 0 {
			violated = index
		}
	}
	contract := typ.Contracts[violated]
	a.addContractError(expressionToken(expr), contract, diagnostics.ValueViolatesContract,
		"use a value satisfying every contract of the named type",
		"value %s violates %s of %s", expr.String(), describeContract(contract), typeDisplayName(typ))
	return true
}

// floatConstantAtWidth returns a known floating or immutable integer value
// rounded to the carrier format, NaN and the infinities included.
// Rules: rules/types/types.md — "Context shaping", § 25(7).
func (a *Analyzer) floatConstantAtWidth(expr ast.Expression, carrier Type, width uint16) (float64, bool) {
	known, ok := a.numericFloatConstantOf(expr, carrier)
	if !ok {
		integer, constant := a.integerConstantValue(expr)
		if !constant || !a.numericConstantExpressionImmutable(expr) {
			return 0, false
		}
		known.value = new(big.Rat).SetInt(integer)
	}
	switch known.special {
	case "nan":
		return math.NaN(), true
	case "infinity":
		return math.Inf(1), true
	case "negative-infinity":
		return math.Inf(-1), true
	}
	if known.value == nil {
		return 0, false
	}
	return floatFromBits(baseFloatBits(known.value, width), width), true
}

// floatFromBits reads a value of the given binary format.
// Rules: rules/types/types.md — "Binary floating-point types".
func floatFromBits(bits uint64, width uint16) float64 {
	if width == 32 {
		return float64(math.Float32frombits(uint32(bits)))
	}
	return math.Float64frombits(bits)
}

// firstViolatedFloatContract returns the source-order index of the first
// contract value violates, or -1 when all hold or one has no resolved
// predicate, whose own diagnostic or runtime check then decides.
// Rules: rules/types/contracts.md — §§ 4–8, 13(2).
func firstViolatedFloatContract(typ Type, value float64, width uint16) int {
	for index, contract := range typ.Contracts {
		predicate := resolvedContractPredicate(typ, index)
		predicate.FormatBits = width
		if floatContractPredicate(&predicate, contract) != "" {
			return -1
		}
		holds := true
		switch predicate.Kind {
		case "Range":
			// An ordered comparison is false for NaN, which no range admits.
			if predicate.MinBits != nil {
				holds = value >= floatFromBits(*predicate.MinBits, width)
			}
			if holds && predicate.MaxBits != nil {
				maximum := floatFromBits(*predicate.MaxBits, width)
				holds = value < maximum || !predicate.MaxStrict && value == maximum
			}
		case "Finite":
			holds = !math.IsNaN(value) && !math.IsInf(value, 0)
		case "In":
			holds = predicate.FloatNaN && math.IsNaN(value)
			for _, member := range predicate.FloatValues {
				holds = holds || value == floatFromBits(member, width)
			}
		}
		if !holds {
			return index
		}
	}
	return -1
}
