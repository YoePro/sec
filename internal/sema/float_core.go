package sema

import (
	"strings"

	"sec/internal/ast"
)

// Floating core members of float, float32, float64 and of every named,
// chained or unit-bearing type over them (core-library.md §§ 9.3–9.4;
// sec-mlir-dialect_package20.md §§ 29–36; MD-150). Abs, classification and
// rounding are read-only properties; Min, Max and Clamp are methods with
// exact-type arguments. SquareRoot stays outside this surface until MathError
// and its core-math package exist (§ 37); ToString keeps its general member.

// floatCoreMethods maps a method name to its parameter count.
var floatCoreMethods = map[string]int{"Min": 1, "Max": 1, "Clamp": 2}

// floatCoreProperties lists the MD-150 read-only instance properties.
var floatCoreProperties = []string{"Abs", "IsFinite", "IsInfinite", "IsNaN", "IsNormal", "IsSubnormal", "Floor", "Ceiling", "Truncate", "Round"}

// floatCoreValueProperty reports a property producing a value of the
// receiver's type (not a classification).
// Rules: rules/library/core-library.md — § 9.4(2).
func floatCoreValueProperty(name string) bool {
	return name == "Abs" || name == "Floor" || name == "Ceiling" || name == "Truncate" || name == "Round"
}

// floatCoreReceiver reports whether typ receives the float member family: a
// primitive binary float or any named, chained or unit-bearing type over one.
// Its semantic kind decides, never an equal backend representation.
// Rules: rules/library/core-library.md — § 9.4(1); rules/compiler/compiler_known_members.md — Amendment MD-150.
func floatCoreReceiver(typ Type) bool {
	return typ.Kind == FloatType
}

// compilerKnownFloatMembers registers the family for the exact receiver type:
// value-producing members keep T, classification returns bool, Clamp is
// Result[T, RangeError]. A constrained receiver's value-producing getter has
// the checked Result[T, ContractError] shape (§ 9.4(4)).
// Rules: rules/library/core-library.md — §§ 9.3–9.4.
func compilerKnownFloatMembers(typ Type) []CompilerKnownMember {
	if !floatCoreReceiver(typ) {
		return nil
	}
	boolType := builtinType("bool")
	members := []CompilerKnownMember{}
	for _, name := range floatCoreProperties {
		result := typ
		if strings.HasPrefix(name, "Is") {
			result = boolType
		} else if hasContracts(typ) {
			result = compilerKnownResult(typ, builtinType("ContractError"))
		}
		members = append(members, CompilerKnownMember{ID: "CKM-FLOAT-" + strings.ToUpper(name), Name: name, Kind: CompilerKnownProperty, Result: result,
			Signature: "property " + name + ": " + typeDisplayName(result)})
	}
	for _, name := range []string{"Min", "Max", "Clamp"} {
		result := typ
		if name == "Clamp" {
			result = compilerKnownResult(typ, builtinType("RangeError"))
		}
		members = append(members, CompilerKnownMember{ID: "CKM-FLOAT-" + strings.ToUpper(name), Name: name, Kind: CompilerKnownMethod, Result: result})
	}
	return members
}

// inferFloatCoreCall checks the arity and the exact-type arguments of a float
// core method call (Min(other: T), Max(other: T), Clamp(minimum: T, maximum:
// T)). Contextual literal shaping may supply a T; any typed argument of
// another carrier, nominal type or unit is rejected, even where an implicit
// unit conversion would otherwise apply.
// Rules: rules/library/core-library.md — § 9.4(5).
func (a *Analyzer) inferFloatCoreCall(expr *ast.CallExpression, receiver Type, member CompilerKnownMember) (Type, expressionValue, bool) {
	count := floatCoreMethods[member.Name]
	if !a.checkCompilerKnownCallArity(expr, typeDisplayName(receiver)+"."+member.Name, count, count) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	for _, argument := range expr.Arguments {
		argumentType, _ := a.inferExpressionWithExpected(argument, receiver)
		if argumentType.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !sameConcreteType(receiver, argumentType) {
			a.addErrorAtTokenWithMetadata(expressionToken(argument), "",
				"Pass a value of exactly "+typeDisplayName(receiver)+"; convert explicitly first, for example "+typeDisplayName(receiver)+"(value), when a different numeric, named or unit type is intended.",
				"%s.%s argument must be %s, got %s", typeDisplayName(receiver), member.Name, typeDisplayName(receiver), typeDisplayName(argumentType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
	}
	return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
}

// rejectCompilerKnownPropertyCall diagnoses calling a compiler-known property
// such as the superseded `value.Abs()`: the property spelling is the only
// public form, with no second API kept for the old call.
// Rules: rules/library/core-library.md — § 9.3; rules/compiler/compiler_known_members.md — Amendment MD-150.
func (a *Analyzer) rejectCompilerKnownPropertyCall(expr *ast.CallExpression, member *ast.MemberExpression, receiver Type, known CompilerKnownMember) {
	a.addErrorAtTokenWithMetadata(member.Property.Token, "",
		"Write "+member.Object.String()+"."+known.Name+" without parentheses; "+known.Name+" is a read-only property.",
		"%s.%s is a property and cannot be called", typeDisplayName(receiver), known.Name)
}

// floatConstrainedValuePropertyBoundary names the not yet implemented checked
// getter of a contract-constrained float (MD-150 § 4): its candidate must be
// validated before a successful T exists, so no unchecked T is produced.
// Rules: rules/library/core-library.md — § 9.4(4).
func (a *Analyzer) floatConstrainedValuePropertyBoundary(expr *ast.MemberExpression, receiver Type, member CompilerKnownMember) bool {
	if !strings.HasPrefix(member.ID, "CKM-FLOAT-") || !floatCoreValueProperty(member.Name) || !hasContracts(receiver) {
		return false
	}
	a.addErrorAtTokenWithMetadata(expr.Property.Token, "",
		"Convert to the carrier explicitly for the unconstrained value, for example float64(value)."+member.Name+"; the checked Result-valued getter of a constrained type is not implemented yet.",
		"%s.%s on the constrained type %s needs contract validation of its result, which this compiler does not implement yet (MD-150 § 4)", typeDisplayName(receiver), member.Name, typeDisplayName(receiver))
	return true
}

// rejectUnavailableFloatConstant enforces MD-150 § 7 on a constrained float:
// Infinity, NegativeInfinity and NaN are unavailable under a range or finite
// contract; the contract-derived Min, Max and Epsilon and constants under
// other contracts are a named implementation boundary. Never a stripped
// contract, an Option or a runtime failure.
// Rules: rules/library/core-library.md — § 9.4(6).
func (a *Analyzer) rejectUnavailableFloatConstant(expr *ast.MemberExpression, owner Type, member CompilerKnownMember) bool {
	if owner.Kind != FloatType || !hasContracts(owner) {
		return false
	}
	switch member.Name {
	case "Infinity", "NegativeInfinity", "NaN":
		excluded := false
		for _, contract := range owner.Contracts {
			switch c := contract.(type) {
			case RangeContract:
				excluded = true
			case MarkerContract:
				excluded = excluded || c.Name == "finite"
			}
		}
		if excluded {
			a.addErrorAtTokenWithMetadata(expr.Property.Token, "",
				"A range or finite contract excludes non-finite values, so "+typeDisplayName(owner)+"."+member.Name+" does not exist; use the carrier's constant explicitly if an unconstrained value is intended.",
				"%s.%s is unavailable: the contracts of %s exclude it", typeDisplayName(owner), member.Name, typeDisplayName(owner))
			return true
		}
	case "Min", "Max", "Epsilon":
	default:
		return false
	}
	a.addErrorAtTokenWithMetadata(expr.Property.Token, "",
		"Use the carrier's constant explicitly, for example float64."+member.Name+", until contract-derived constants of constrained types are implemented.",
		"%s.%s on the constrained type %s needs contract-derived validation, which this compiler does not implement yet (MD-150 § 7)", typeDisplayName(owner), member.Name, typeDisplayName(owner))
	return true
}

// StaticMemberOwnerOf returns the type whose associated member `T.Member`
// names, as resolved for compiler-known associated properties such as
// int32.Bits or float64.Max.
func (a *Analyzer) StaticMemberOwnerOf(member *ast.MemberExpression) (Type, bool) {
	if a == nil || member == nil || member.Property == nil {
		return Type{}, false
	}
	if _, known := a.compilerKnownMemberFacts[sourceTokenLocation(member.Property.Token)]; !known {
		return Type{}, false
	}
	path, ok := typePathFromExpression(member.Object)
	if !ok {
		return Type{}, false
	}
	typ, ok := a.types[a.resolveTypeName(path)]
	return typ, ok
}

// staticCompilerKnownPropertyReceiver reports whether a call receiver such as
// `float64.NegativeInfinity` in `float64.NegativeInfinity.Abs()` is a
// compiler-known associated property value rather than a type path.
func (a *Analyzer) staticCompilerKnownPropertyReceiver(receiver ast.Expression) bool {
	member, ok := receiver.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return false
	}
	path, ok := typePathFromExpression(member.Object)
	if !ok {
		return false
	}
	owner, ok := a.types[a.resolveTypeName(path)]
	if !ok {
		return false
	}
	known, ok := compilerKnownMember(owner, member.Property.Value, true)
	return ok && known.Kind == CompilerKnownProperty
}

// reportMisspelledNumericProperty diagnoses a numeric associated property
// written in another case, such as float64.max for float64.Max: the
// PascalCase spelling is the only one (core-library.md § 7.1, decided
// 2026-10-26).
func (a *Analyzer) reportMisspelledNumericProperty(typ Type, expr *ast.MemberExpression) bool {
	if !isIntegerType(typ) && typ.Kind != FloatType {
		return false
	}
	for _, member := range compilerKnownStaticMembers(typ) {
		if member.Kind == CompilerKnownProperty && member.Name != expr.Property.Value && strings.EqualFold(member.Name, expr.Property.Value) {
			a.addErrorAtTokenWithMetadata(expr.Property.Token, "",
				"Numeric associated properties are spelled in PascalCase: use "+typeDisplayName(typ)+"."+member.Name+".",
				"%s has no associated property %s; did you mean %s?", typeDisplayName(typ), expr.Property.Value, member.Name)
			return true
		}
	}
	return false
}
