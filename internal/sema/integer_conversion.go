package sema

import (
	"math/big"
	"strings"

	"sec/internal/ast"
)

// ResolvedIntegerConversion is Sema's plan for an explicit conversion
// between two built-in integer types (`int(x)`, `int8(x)`, `uint(x)`, ...).
// Exact means no runtime failure branch is needed; Proof retains why. A
// non-exact conversion needs the checked form (ConversionError) and `try`,
// and is never lowered as numeric.convert-exact.
//
// Rules:
//   - rules/types/types.md — "Explicit conversions", "Exact integer conversion proof"
//   - rules/compiler/semantic_ir.md — § 124
//   - rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 44, 60–63 (NumericConvertExactOp)
type ResolvedIntegerConversion struct {
	SourceType Type
	TargetType Type
	Exact      bool
	Proof      IntegerConversionProof
	// NamedSource and NamedTarget are set when an endpoint is a named integer
	// with another carrier than the opposite endpoint (`int(percent)` for a
	// Percent over int8). SourceType and TargetType are then the carriers the
	// proof compares; nominal identity is left and introduced around them.
	NamedSource, NamedTarget *Type
}

// IntegerConversionProofBasis names what an exactness proof rests on.
type IntegerConversionProofBasis string

const (
	// IntegerConversionUnproven: the source domain may not fit the target.
	IntegerConversionUnproven IntegerConversionProofBasis = ""
	// IntegerConversionConstant: a compile-time constant validated against
	// the target domain.
	IntegerConversionConstant IntegerConversionProofBasis = "constant"
	// IntegerConversionSourceDomain: the complete source type domain fits.
	IntegerConversionSourceDomain IntegerConversionProofBasis = "source-domain"
	// IntegerConversionClosedEnumDomain: every declared value class of a
	// closed enum fits (aliases do not enlarge the domain).
	IntegerConversionClosedEnumDomain IntegerConversionProofBasis = "closed-enum-domain"
	// IntegerConversionOpenEnumDomain: the complete 0..2^N-1 domain of an
	// open bit[N] enum fits; its named cases never bound it.
	IntegerConversionOpenEnumDomain IntegerConversionProofBasis = "open-enum-domain"
	// IntegerConversionValueInterval: the argument's proven value interval at
	// this call fits, although its type domain does not (types.md § 25(7)).
	IntegerConversionValueInterval IntegerConversionProofBasis = "value-interval"
)

// IntegerConversionProof is the plan-compatible exactness contract Semantic
// IR consumes instead of rediscovering domains or widths (MD-104). The
// domains are the ones the proof compared; PlanPointerWidthBits is the
// selected CompilationPlan's width when the proof depends on target-sized
// types, and zero when it holds on every supported plan.
type IntegerConversionProof struct {
	Basis                IntegerConversionProofBasis
	SourceMin, SourceMax *big.Int
	TargetMin, TargetMax *big.Int
	PlanPointerWidthBits uint16
}

// Proven reports whether the proof establishes exactness.
func (p IntegerConversionProof) Proven() bool {
	return p.Basis != IntegerConversionUnproven
}

// recordIntegerConversion publishes the plan of an integer-family conversion
// call: between built-in integers, and since P20 also to or from char and
// rune, whose numeric domains are 0..255 and the Unicode scalar values.
//
// Rules:
//   - rules/types/types.md — § 22.1 named types, § 25 "Explicit conversions"
//   - rules/types/contracts.md — §§ 12, 13
func (a *Analyzer) recordIntegerConversion(call *ast.CallExpression, target, source Type) {
	delete(a.resolvedIntegerConversions, call)
	if call == nil || len(call.Arguments) != 1 {
		return
	}
	target, source, namedTarget, namedSource, ok := a.integerConversionCarriers(call, target, source)
	if !ok || !isIntegerFamilyConversion(target, source) {
		return
	}
	var constant *big.Int
	if value, ok := a.integerConstantValue(call.Arguments[0]); ok {
		constant = value
	} else if value, ok := characterLiteralValue(call.Arguments[0]); ok {
		// A character literal is its scalar value (types.md § 25(7)).
		constant = value
	}
	proof := a.integerConversionProof(target, source, constant)
	if !proof.Proven() {
		proof = a.valueIntervalConversionProof(target, source, call.Arguments[0])
	}
	if a.resolvedIntegerConversions == nil {
		a.resolvedIntegerConversions = map[*ast.CallExpression]ResolvedIntegerConversion{}
	}
	a.resolvedIntegerConversions[call] = ResolvedIntegerConversion{SourceType: source, TargetType: target, Exact: proof.Proven(), Proof: proof, NamedSource: namedSource, NamedTarget: namedTarget}
}

// integerConversionCarriers replaces a named integer endpoint by its built-in
// carrier when the carriers differ. Conversions that share a carrier, and a
// constant that shapes directly into a named target, stay with
// ResolvedNamedConversion; a constrained target keeps its contract plan.
//
// Rules:
//   - rules/types/types.md — § 22.1 named types, § 25 "Explicit conversions"
//   - rules/types/contracts.md — §§ 12, 13
func (a *Analyzer) integerConversionCarriers(call *ast.CallExpression, target, source Type) (Type, Type, *Type, *Type, bool) {
	if !target.Named && !source.Named {
		return target, source, nil, nil, true
	}
	if !isIntegerType(target) || !isIntegerType(source) || !namedConversionEndpoint(target) || !namedConversionSource(source) {
		return target, source, nil, nil, false
	}
	targetCarrier, targetOK := a.namedScalarCarrier(target)
	sourceCarrier, sourceOK := a.namedScalarCarrier(source)
	if !targetOK || !sourceOK || sameConcreteType(targetCarrier, sourceCarrier) {
		return target, source, nil, nil, false
	}
	var namedTarget, namedSource *Type
	if target.Named {
		if _, constant := a.integerConstantValue(call.Arguments[0]); constant && !source.Named {
			return target, source, nil, nil, false
		}
		namedTarget = &target
	}
	if source.Named {
		namedSource = &source
	}
	return targetCarrier, sourceCarrier, namedTarget, namedSource, true
}

// integerConversionProof proves a conversion exact for the selected
// CompilationPlan (MD-104 Option A): target-sized int and uint take the
// plan's width. Without a resolved plan the proof must hold at every
// supported width (32 and 64 bits), never at an assumed default. A constant
// argument is proved by its exact value; an enum source by its semantic
// domain (closed: declared value classes; open bit[N]: 0..2^N-1).
//
// Rules:
//   - rules/types/types.md — "Exact integer conversion proof"
//   - rules/declarations/enums.md — closed and open enum domains
func (a *Analyzer) integerConversionProof(target, source Type, constant *big.Int) IntegerConversionProof {
	widths := []uint16{32, 64}
	if a.scalarPlanWidthBits != 0 {
		widths = []uint16{a.scalarPlanWidthBits}
	}
	basis := IntegerConversionSourceDomain
	switch {
	case constant != nil:
		basis = IntegerConversionConstant
	case enumIsOpen(source):
		basis = IntegerConversionOpenEnumDomain
	case source.Kind == EnumType:
		basis = IntegerConversionClosedEnumDomain
	}
	proof := IntegerConversionProof{Basis: basis}
	for _, width := range widths {
		targetMin, targetMax, ok := scalarIntegerDomain(portableDomainType(target, width))
		if !ok {
			return IntegerConversionProof{}
		}
		sourceMin, sourceMax, ok := a.conversionSourceDomain(source, constant, width)
		if !ok || sourceMin.Cmp(targetMin) < 0 || sourceMax.Cmp(targetMax) > 0 {
			return IntegerConversionProof{}
		}
		// A rune also excludes the surrogates inside its numeric range,
		// unless the source is itself a char or rune.
		if target.Kind == RuneType && source.Kind != RuneType && source.Kind != CharType && intervalIntersectsSurrogates(sourceMin, sourceMax) {
			return IntegerConversionProof{}
		}
		proof.SourceMin, proof.SourceMax, proof.TargetMin, proof.TargetMax = sourceMin, sourceMax, targetMin, targetMax
	}
	if a.scalarPlanWidthBits != 0 && (isTargetSizedInteger(target) || isTargetSizedInteger(source)) {
		proof.PlanPointerWidthBits = a.scalarPlanWidthBits
	}
	return proof
}

// valueIntervalConversionProof is the exactness proof of a conversion whose
// argument holds only target values here, such as inside a guarding if: the
// same interval that lets the conversion stand without try. An enum source
// has no value interval of its own.
//
// Rules:
//   - rules/types/types.md — § 25(5), (7), § 25.1
func (a *Analyzer) valueIntervalConversionProof(target, source Type, argument ast.Expression) IntegerConversionProof {
	if source.Kind == EnumType || target.Kind == EnumType {
		return IntegerConversionProof{}
	}
	if _, mayFail := a.integerFamilyConversionMayFail(target, source, argument); mayFail {
		return IntegerConversionProof{}
	}
	proof := IntegerConversionProof{Basis: IntegerConversionValueInterval}
	widths := []uint16{32, 64}
	if a.scalarPlanWidthBits != 0 {
		widths = []uint16{a.scalarPlanWidthBits}
	}
	for _, width := range widths {
		at := domainAtWidth(source, width)
		targetMin, targetMax, targetOK := scalarIntegerDomain(domainAtWidth(target, width))
		_, _, sourceOK := scalarIntegerDomain(at)
		if !targetOK || !sourceOK {
			return IntegerConversionProof{}
		}
		minimum, maximum, known := a.scalarValueInterval(argument, at)
		if !known {
			return IntegerConversionProof{}
		}
		proof.SourceMin, proof.SourceMax, proof.TargetMin, proof.TargetMax = minimum, maximum, targetMin, targetMax
	}
	if a.scalarPlanWidthBits != 0 && (isTargetSizedInteger(target) || isTargetSizedInteger(source)) {
		proof.PlanPointerWidthBits = a.scalarPlanWidthBits
	}
	return proof
}

// conversionSourceDomain is the value domain a conversion proof may assume
// for its source at one target width.
func (a *Analyzer) conversionSourceDomain(source Type, constant *big.Int, width uint16) (*big.Int, *big.Int, bool) {
	if constant != nil {
		return new(big.Int).Set(constant), new(big.Int).Set(constant), true
	}
	if source.Kind != EnumType {
		return scalarIntegerDomain(portableDomainType(source, width))
	}
	if enumIsOpen(source) {
		return openEnumIntegerDomain(source)
	}
	return closedEnumIntegerDomain(source)
}

// enumIsOpenBitDomain reports a bit[N]-backed hardware enum, whose domain is
// open over its complete bit width (enums.md § 2). An unresolved width stays
// open so it cannot fall through to a closed-case-only proof.
func enumIsOpenBitDomain(typ Type) bool {
	return typ.Kind == EnumType && (typ.Underlying == "bit" || strings.HasPrefix(typ.Underlying, "bit["))
}

// isTargetSizedInteger reports int and uint, whose width the plan selects.
// An enum source's proof domain is its declared or bit domain, which no plan
// changes.
func isTargetSizedInteger(typ Type) bool {
	return typ.Kind != EnumType && (typ.Name == "int" || typ.Name == "uint")
}

// ResolvedIntegerConversionOf returns the recorded plan without inference.
func (a *Analyzer) ResolvedIntegerConversionOf(call *ast.CallExpression) (ResolvedIntegerConversion, bool) {
	if a == nil || call == nil {
		return ResolvedIntegerConversion{}, false
	}
	plan, ok := a.resolvedIntegerConversions[call]
	return plan, ok
}

// isBuiltinConversionInteger admits the built-in signed and unsigned integer
// types; named, unit-bearing, contract, char and rune types keep their own
// conversion rules.
func isBuiltinConversionInteger(typ Type) bool {
	return (typ.Kind == IntType || typ.Kind == UintType) && !typ.Named && len(typ.Contracts) == 0 && !hasUnitSemantics(typ)
}

// isCharacterConversionScalar admits the primitive char and rune types.
func isCharacterConversionScalar(typ Type) bool {
	return (typ.Kind == CharType || typ.Kind == RuneType) && !typ.Named && len(typ.Contracts) == 0
}

// isIntegerFamilyConversion admits a conversion between built-in integers, or
// between a char or rune and a built-in integer, char or rune (types.md
// § 9.4(8); package20.md §§ 44, 56; the rune InvalidScalar of P20-15).
func isIntegerFamilyConversion(target, source Type) bool {
	if isBuiltinConversionInteger(target) && isBuiltinConversionInteger(source) {
		return true
	}
	family := func(typ Type) bool { return isBuiltinConversionInteger(typ) || isCharacterConversionScalar(typ) }
	return family(target) && family(source) && (isCharacterConversionScalar(target) || isCharacterConversionScalar(source)) && !sameConcreteType(target, source)
}

// recordForRangeStep publishes the compile-time value of an explicit range
// step, so lowering can choose the progression direction without
// re-evaluating it (flowcontrol_for.md §§ 23, 26).
func (a *Analyzer) recordForRangeStep(stmt *ast.ForStatement) {
	if stmt == nil || stmt.Step == nil {
		return
	}
	if value, ok := a.integerConstantValue(stmt.Step); ok {
		a.resolvedForRangeSteps[stmt] = new(big.Int).Set(value)
	} else {
		delete(a.resolvedForRangeSteps, stmt)
	}
}

// ResolvedForRangeStepOf returns the compile-time value of a for loop's
// explicit integer step, when it is a compile-time constant.
func (a *Analyzer) ResolvedForRangeStepOf(stmt *ast.ForStatement) (*big.Int, bool) {
	if a == nil || stmt == nil {
		return nil, false
	}
	value, ok := a.resolvedForRangeSteps[stmt]
	if !ok {
		return nil, false
	}
	return new(big.Int).Set(value), true
}
