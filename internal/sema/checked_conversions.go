package sema

import (
	"math/big"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// TryFailureConversion is an explicit scalar conversion whose target cannot
// represent every value the source may hold (ConversionError).
const TryFailureConversion TryFailureKind = "conversion"

// ConversionFailureKind names the ConversionError variant a checked
// conversion can produce, retaining declared contracts as a separate category.
type ConversionFailureKind string

const (
	ConversionFailureOutOfRange    ConversionFailureKind = "OutOfRange"
	ConversionFailureInvalidScalar ConversionFailureKind = "InvalidScalar"
	ConversionFailurePrecisionLoss ConversionFailureKind = "PrecisionLoss"
	// ConversionFailureContract is declared named-string validation, not an
	// intrinsic numeric-domain check. Its try point stays TryFailureContract.
	ConversionFailureContract ConversionFailureKind = "Contract"
)

// checkedConversion records one explicit conversion that is legal but may
// fail at run time. It is accepted only under try, which converts the
// failure into ConversionError.
type checkedConversion struct {
	source  Type
	target  Type
	failure ConversionFailureKind
	// failures lists every intrinsic variant in runtime priority order;
	// failure is its first entry.
	failures []ConversionFailureKind
}

// recordCheckedConversion classifies an explicit conversion call once its
// target type is known. Integer-family conversions (including byte, char,
// and rune) compare the compiler-proven value interval of the argument with
// the target's intrinsic domain, so constants and values refined by
// dominating conditions need no runtime check; rune additionally excludes
// surrogate code points. Conversions involving a binary floating or decimal
// type, Sec-only and c:: alike, are classified by numericConversionMayFail
// (checked_numeric_conversions.go). Declared contracts of constrained named types and unit
// conversions keep their own paths.
//
// Rules:
//   - rules/types/types.md — § 25(5) "Explicit conversions": a conversion that may fail requires try
//   - rules/mlir/normative-sync/sec_float_numeric_sync_v1.md — §§ 12–15 floating conversions
//   - rules/platform/ffi.md — §8 "C-to-Sec and Sec-to-C scalar conversions"
//   - rules/corrections/applied/md012-md022-conversion-errors-ffi-literals-correction-20261008.md — §2.5, §4.1–4.8
func (a *Analyzer) recordCheckedConversion(call *ast.CallExpression, target, source Type) {
	// Without try, a contract failure panics (contracts.md § 12(2)–(4),
	// types.md § 45A(3), MD-131); the conversion effect records it.
	if call == nil || len(call.Arguments) != 1 || len(target.Contracts) > 0 ||
		hasUnitSemantics(target) || hasUnitSemantics(source) {
		return
	}
	argument := call.Arguments[0]
	switch argument.(type) {
	case *ast.IntegerLiteral, *ast.FloatLiteral, *ast.BooleanLiteral, *ast.CharLiteral, *ast.StringLiteral:
		return
	}
	if failure, domainMayFail := conversionDomainMayFail(target, source); domainMayFail {
		// The relation can fail for some source values, so try may protect
		// it even where this target's proof shows the value fits; source stays
		// valid across targets with different int and uint widths.
		a.fallibleConversionRelations[call] = failure
	} else {
		delete(a.fallibleConversionRelations, call)
	}
	// Every conversion that may fail requires try, for Sec-only scalars
	// (types.md "Explicit conversions") as for c:: scalars (ffi.md §8).
	// Deliberate low-bit reinterpretation, such as signed values passed in
	// unsigned syscall register words, uses bit[N](value) (MD-056).
	if plan, ok := a.resolvedIntegerConversions[call]; ok && plan.Exact {
		// Proven exact for the selected CompilationPlan, or for every
		// supported width without one (MD-104).
		delete(a.checkedConversions, call)
		return
	}
	failures := a.conversionMayFail(target, source, argument)
	if len(failures) == 0 {
		// A body can be analyzed more than once (summary passes see fewer
		// path facts); the latest analysis of the call decides.
		delete(a.checkedConversions, call)
		return
	}
	a.checkedConversions[call] = checkedConversion{source: source, target: target, failure: failures[0], failures: failures}
}

// conversionMayFail returns the intrinsic ConversionError variants one
// explicit conversion can still produce after Sema's value proof, in runtime
// priority order; empty means the conversion is proved exact.
//
// Rules:
//   - rules/types/types.md — § 25(5), § 25(7), § 25(9) "Explicit conversions"
func (a *Analyzer) conversionMayFail(target, source Type, argument ast.Expression) []ConversionFailureKind {
	if failure, mayFail := a.integerFamilyConversionMayFail(target, source, argument); mayFail {
		return []ConversionFailureKind{failure}
	}
	if sameConcreteType(target, source) {
		return nil
	}
	failures, _ := a.numericConversionMayFail(target, source, argument)
	return failures
}

func (a *Analyzer) integerFamilyConversionMayFail(target, source Type, argument ast.Expression) (ConversionFailureKind, bool) {
	if sameConcreteType(target, source) {
		return "", false
	}
	// A target-sized int or uint without a domain of its own (an inferred
	// `int` local) takes the selected plan's width, or must fit at every
	// supported width without one; it is never assumed to fit.
	widths := []uint16{32, 64}
	if a.scalarPlanWidthBits != 0 {
		widths = []uint16{a.scalarPlanWidthBits}
	}
	for _, width := range widths {
		if failure, mayFail := a.integerFamilyConversionMayFailAt(domainAtWidth(target, width), domainAtWidth(source, width), argument); mayFail {
			return failure, true
		}
	}
	return "", false
}

// domainAtWidth gives a target-sized int or uint that lacks a domain the
// domain of one pointer width; a type with a domain keeps it.
//
// Rules:
//   - rules/types/types.md — "Exact integer conversion proof"
func domainAtWidth(typ Type, width uint16) Type {
	if _, _, ok := scalarIntegerDomain(typ); ok {
		return typ
	}
	return portableDomainType(typ, width)
}

// integerFamilyConversionMayFailAt compares the argument's proven interval
// with the target domain at one pointer width.
//
// Rules:
//   - rules/types/types.md — § 25(5) "Explicit conversions", "Exact integer conversion proof"
func (a *Analyzer) integerFamilyConversionMayFailAt(target, source Type, argument ast.Expression) (ConversionFailureKind, bool) {
	targetMin, targetMax, targetIsInteger := scalarIntegerDomain(target)
	if _, _, sourceIsInteger := scalarIntegerDomain(source); targetIsInteger && sourceIsInteger {
		valueMin, valueMax, known := a.scalarValueInterval(argument, source)
		if !known {
			return ConversionFailureOutOfRange, true
		}
		if valueMin.Cmp(targetMin) < 0 || valueMax.Cmp(targetMax) > 0 {
			if target.Kind == RuneType {
				return ConversionFailureInvalidScalar, true
			}
			return ConversionFailureOutOfRange, true
		}
		// A rune source, named or not, already holds a scalar value.
		if target.Kind == RuneType && source.Kind != RuneType && intervalIntersectsSurrogates(valueMin, valueMax) {
			return ConversionFailureInvalidScalar, true
		}
		return "", false
	}
	return "", false
}

// scalarIntegerDomain returns the intrinsic value domain of an integer-family
// scalar, ignoring declared contracts: built-in and c:: integers, byte,
// char (0..255), and rune (0..0x10FFFF; surrogates are excluded separately).
func scalarIntegerDomain(typ Type) (*big.Int, *big.Int, bool) {
	switch typ.Kind {
	case CharType:
		return big.NewInt(0), big.NewInt(255), true
	case RuneType:
		return big.NewInt(0), big.NewInt(0x10FFFF), true
	case IntType, UintType:
		if typ.MinInteger == nil || typ.MaxInteger == nil {
			return nil, nil, false
		}
		return new(big.Int).Set(typ.MinInteger), new(big.Int).Set(typ.MaxInteger), true
	}
	return nil, nil, false
}

// scalarValueInterval is the proven value interval of a conversion argument:
// the value-aware integer interval where Sema has one, otherwise the source
// type's domain. A rune source never holds a surrogate.
func (a *Analyzer) scalarValueInterval(argument ast.Expression, source Type) (*big.Int, *big.Int, bool) {
	domainMin, domainMax, ok := scalarIntegerDomain(source)
	if !ok {
		// An inferred int or uint local has no domain of its own; only a
		// known value bounds it, whatever width the target selects.
		if value, constant := a.constantConditionIntegerValue(argument); constant && isIntegerType(source) {
			return value, value, true
		}
		return nil, nil, false
	}
	if isIntegerType(source) {
		// Checked arithmetic never yields a value outside its type, so the
		// proven interval is clamped to the source domain.
		if minimum, maximum, known := a.integerInterval(argument); known {
			raiseMin(minimum, domainMin)
			lowerMax(maximum, domainMax)
			return minimum, maximum, true
		}
	}
	return domainMin, domainMax, true
}

func intervalIntersectsSurrogates(minimum, maximum *big.Int) bool {
	return minimum.Cmp(big.NewInt(0xDFFF)) <= 0 && maximum.Cmp(big.NewInt(0xD800)) >= 0
}

// conversionDomainMayFail compares the complete source and target domains,
// ignoring any value proof. Target-sized int and uint are compared at every
// supported width (32 and 64 bits), so the relation, and therefore whether
// try may protect it, does not depend on the selected target.
func conversionDomainMayFail(target, source Type) (ConversionFailureKind, bool) {
	if sameConcreteType(target, source) {
		return "", false
	}
	for _, width := range []uint16{32, 64} {
		if failure, mayFail := conversionDomainMayFailAt(portableDomainType(target, width), portableDomainType(source, width)); mayFail {
			return failure, true
		}
	}
	return "", false
}

// portableDomainType gives target-sized int and uint the domain of one
// supported pointer width; every other type keeps its own domain.
func portableDomainType(typ Type, width uint16) Type {
	switch typ.Name {
	case "int":
		return targetSignedIntegerType("int", width)
	case "uint":
		return targetUnsignedIntegerType("uint", width)
	case "float":
		// MD-014: plain float has the platform width.
		typ.FloatBits = int(width)
	}
	return typ
}

func conversionDomainMayFailAt(target, source Type) (ConversionFailureKind, bool) {
	targetMin, targetMax, targetOK := scalarIntegerDomain(target)
	sourceMin, sourceMax, sourceOK := scalarIntegerDomain(source)
	if isIntegerType(source) || isIntegerType(target) || !sourceOK || !targetOK {
		var minimum, maximum *big.Int
		if isIntegerType(source) && sourceOK {
			minimum, maximum = sourceMin, sourceMax
		}
		if failures, handled := numericConversionFailures(target, source, minimum, maximum); handled {
			if len(failures) == 0 {
				return "", false
			}
			return failures[0], true
		}
	}
	if !targetOK || !sourceOK {
		return "", false
	}
	if sourceMin.Cmp(targetMin) < 0 || sourceMax.Cmp(targetMax) > 0 {
		if target.Kind == RuneType {
			return ConversionFailureInvalidScalar, true
		}
		return ConversionFailureOutOfRange, true
	}
	if target.Kind == RuneType && source.Kind != RuneType && source.Kind != CharType && intervalIntersectsSurrogates(sourceMin, sourceMax) {
		return ConversionFailureInvalidScalar, true
	}
	return "", false
}

// appendCheckedConversionPoint adds the ConversionError failure point of a
// conversion protected by a try and marks it protected: an enforced checked
// conversion anywhere in the protected expression, or, as the try's own
// operand, any conversion whose relation can fail (even where this target
// proves the value fits). Nested Sec-only conversions stay outside the
// failure set until MD-056 allows their try requirement to be enforced.
func (a *Analyzer) appendCheckedConversionPoint(points []TryFailurePoint, call ast.Expression, root bool) []TryFailurePoint {
	conversion, checked := a.checkedConversions[call]
	if checked && conversion.failure == ConversionFailureContract {
		return points // The ordinary contract point owns this failure.
	}
	_, relation := a.fallibleConversionRelations[call]
	if !checked && !(relation && root) {
		return points
	}
	a.protectedCheckedConversions[call] = true
	return append(points, TryFailurePoint{Kind: TryFailureConversion, ErrorType: a.types["ConversionError"], Expression: call, Token: expressionToken(call)})
}

// CheckedConversionOf returns the intrinsic failure a checked explicit
// conversion can produce, for lowering and tooling.
func (a *Analyzer) CheckedConversionOf(call *ast.CallExpression) (ConversionFailureKind, bool) {
	if a == nil {
		return "", false
	}
	conversion, ok := a.checkedConversions[call]
	if ok && conversion.failure == ConversionFailureContract {
		return "", false // Not an intrinsic scalar conversion.
	}
	return conversion.failure, ok
}

// reportCheckedConversions rejects every checked conversion that no try
// protects, once all bodies are analyzed.
func (a *Analyzer) reportCheckedConversions() {
	calls := make([]ast.Expression, 0, len(a.checkedConversions))
	for call := range a.checkedConversions {
		if !a.protectedCheckedConversions[call] {
			calls = append(calls, call)
		}
	}
	sort.SliceStable(calls, func(i, j int) bool {
		left, right := expressionToken(calls[i]), expressionToken(calls[j])
		if left.File != right.File {
			return left.File < right.File
		}
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		return left.Column < right.Column
	})
	for _, call := range calls {
		conversion := a.checkedConversions[call]
		a.addErrorAtTokenWithMetadata(expressionToken(call), diagnostics.CheckedConversionRequiresTry,
			"Write try before the conversion to propagate ConversionError, handle it with try ... { Err(_) => ... }, or prove the value range first (for example with an if condition).",
			"converting %s to %s may fail with %s and requires try", typeDisplayName(conversion.source), typeDisplayName(conversion.target), conversionFailureList(conversion.checkedFailures()))
	}
}

// checkedFailures is the complete variant list of a checked conversion;
// conversions recorded with only their primary failure report that one.
func (c checkedConversion) checkedFailures() []ConversionFailureKind {
	if len(c.failures) > 0 {
		return c.failures
	}
	return []ConversionFailureKind{c.failure}
}

// CheckedConversionFailuresOf returns every intrinsic ConversionError variant
// a checked explicit conversion can produce, in runtime priority order
// (NonFinite, OutOfRange, PrecisionLoss), for lowering and tooling.
//
// Rules:
//   - rules/mlir/normative-sync/sec_float_numeric_sync_v1.md — § 12 "Error priority"
func (a *Analyzer) CheckedConversionFailuresOf(call ast.Expression) []ConversionFailureKind {
	if a == nil {
		return nil
	}
	conversion, ok := a.checkedConversions[call]
	if !ok || conversion.failure == ConversionFailureContract {
		return nil
	}
	return append([]ConversionFailureKind(nil), conversion.checkedFailures()...)
}
