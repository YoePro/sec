package sema

import "sec/internal/ast"

// ResolvedNamedConversion is Sema's plan for an explicit conversion between a
// named integer type and its base, or between two named types over the same
// carrier (`Meters(1)`, `int(distance)`). The value is unchanged; only its
// nominal identity changes, so lowering needs no runtime check. Conversions
// that change the carrier, involve units or validate contracts keep their own
// plans. Owning execution-handle conversions additionally retain the ordinary
// transfer and lifecycle facts (types.md §22.1); their physical lowering has a
// separate unsupported boundary until TASK-000037 is implemented.
//
// Rules:
//   - rules/types/types.md — Named types, "Explicit conversions"
//   - rules/compiler/semantic_ir.md — §§ 7(4), 59(2)–(3)
type ResolvedNamedConversion struct {
	// handleLifecycle is the existing compile-time lifecycle fact at an owning
	// execution-handle conversion, not new runtime bookkeeping (MD-166 §3(2)).
	handleLifecycle resourceLifecycleState
	SourceType      Type
	TargetType      Type
}

// recordNamedConversion publishes the plan for an accepted explicit conversion
// whose endpoints share one carrier and at least one is named.
func (a *Analyzer) recordNamedConversion(call *ast.CallExpression, target, source Type) {
	if call == nil || len(call.Arguments) != 1 {
		return
	}
	delete(a.resolvedNamedConversions, call)
	if a.recordLiteralConversion(call, target, source) || !target.Named && !source.Named {
		return
	}
	if namedAggregateConversion(target, source) || target.Kind == FunctionType && source.Kind == FunctionType && !sameConcreteType(target, source) {
		a.publishNamedConversion(call, ResolvedNamedConversion{SourceType: source, TargetType: target})
		return
	}
	// Leaving a constrained named type can never violate a contract, so a
	// constrained source shares the identity-only conversion; a constrained
	// target needs the checked conversion (named_contract_conversion.go).
	// Rules: rules/types/contracts.md — §§ 12, 13.
	if !namedConversionEndpoint(target) || !namedConversionSource(source) {
		return
	}
	targetCarrier, ok := a.namedScalarCarrier(target)
	sourceCarrier, sourceOK := a.namedScalarCarrier(source)
	if !ok || !sourceOK {
		return
	}
	if !sameConcreteType(targetCarrier, sourceCarrier) {
		// An integer constant shapes directly into the carrier; the explicit
		// conversion already validated that it fits (operators.md "Named types").
		// A character literal shapes into a named char or rune the same way.
		_, constant := a.integerConstantValue(call.Arguments[0])
		_, character := a.shapeCharacterLiteral(call.Arguments[0], targetCarrier)
		if !character && (!constant || source.Named || !isIntegerType(targetCarrier)) {
			return
		}
		source = targetCarrier
	}
	a.publishNamedConversion(call, ResolvedNamedConversion{SourceType: source, TargetType: target})
}

// recordLiteralConversion publishes the plan of an untyped numeric literal
// converted to a float or decimal type (`Meters(1.5)`, `float(-2)`): the
// literal takes the target carrier's value, so no runtime conversion exists.
// The explicit conversion already validated that the value fits.
// Rules: rules/types/types.md — §§ 17, 24, 25.
func (a *Analyzer) recordLiteralConversion(call *ast.CallExpression, target, source Type) bool {
	if target.Kind != FloatType && target.Kind != DecimalType || source.Named || !namedConversionEndpoint(target) ||
		!isNumericLiteral(call.Arguments[0]) {
		return false
	}
	carrier, ok := a.namedScalarCarrier(target)
	if !ok {
		return false
	}
	if shaped, valid := a.contextualNumericLiteralType(call.Arguments[0], source, carrier); !valid || !sameConcreteType(shaped, carrier) {
		return false
	}
	a.publishNamedConversion(call, ResolvedNamedConversion{SourceType: carrier, TargetType: target})
	return true
}

// namedAggregateConversion reports a conversion between a struct, union or
// fixed array type and a type that names it, or between two types naming the
// same one. The value is copied, so both must be copied and destroyed
// trivially. An accepted conversion of a function value always keeps its
// representation and may move its operand.
// Rules: rules/types/types.md — §§ 22.1, 25; rules/memory/layout.md — § 18.
func namedAggregateConversion(target, source Type) bool {
	_, fixed := FixedArrayLength(target)
	if target.Kind != source.Kind || target.Kind != StructType && target.Kind != UnionType && !fixed || sameConcreteType(target, source) || len(target.Contracts) != 0 {
		return false
	}
	carrier := func(typ Type) Type {
		for typ.Named && typ.NamedBase != nil {
			typ = *typ.NamedBase
		}
		return typ
	}
	return sameConcreteType(carrier(target), carrier(source)) &&
		CopyClassificationOf(source) == CopyTrivial && TriviallyDestructible(source) &&
		CopyClassificationOf(target) == CopyTrivial && TriviallyDestructible(target)
}

// publishNamedConversion records one resolved plan.
// Rules: rules/types/types.md — Named types.
func (a *Analyzer) publishNamedConversion(call *ast.CallExpression, plan ResolvedNamedConversion) {
	if a.resolvedNamedConversions == nil {
		a.resolvedNamedConversions = map[*ast.CallExpression]ResolvedNamedConversion{}
	}
	a.resolvedNamedConversions[call] = plan
}

// namedConversionEndpoint admits an integer, float, decimal, bool, char, rune or string type without
// units or contracts; a named string over builtin string keeps its UTF-8
// value and changes only nominal identity (types.md § 26(2)), as a named raw or
// C function pointer keeps its address.
func namedConversionEndpoint(typ Type) bool {
	return namedConversionSource(typ) && len(typ.Contracts) == 0
}

// namedConversionSource admits the source of an identity-only conversion:
// an endpoint, or a constrained named integer whose contracts are left behind.
// Rules: rules/types/contracts.md — §§ 12, 13; rules/types/types.md — Named types.
func namedConversionSource(typ Type) bool {
	return (isIntegerType(typ) || typ.Kind == FloatType || typ.Kind == DecimalType || typ.Kind == BoolType || typ.Kind == CharType || typ.Kind == RuneType || IsStringValueType(typ) || isNullablePointerType(typ)) && typ.Unit == "" && typ.Dimension.IsZero()
}

// namedScalarCarrier follows a named type's declared base chain to the
// built-in type it ends in.
func (a *Analyzer) namedScalarCarrier(typ Type) (Type, bool) {
	for depth := 0; typ.Named && depth < 64; depth++ {
		switch {
		case typ.NamedBase != nil:
			typ = *typ.NamedBase
		default:
			base, found := a.types[typ.Underlying]
			if !found || typ.Underlying == typ.Name {
				return Type{}, false
			}
			typ = base
		}
	}
	return typ, !typ.Named
}

// NamedScalarCarrierOf returns the built-in type a named type's base chain
// ends in.
// Rules: rules/types/types.md — Named types.
func (a *Analyzer) NamedScalarCarrierOf(typ Type) (Type, bool) {
	if a == nil {
		return Type{}, false
	}
	return a.namedScalarCarrier(typ)
}

// ResolvedNamedConversionOf returns the recorded plan without inference.
func (a *Analyzer) ResolvedNamedConversionOf(call *ast.CallExpression) (ResolvedNamedConversion, bool) {
	if a == nil || call == nil {
		return ResolvedNamedConversion{}, false
	}
	plan, ok := a.resolvedNamedConversions[call]
	return plan, ok
}
