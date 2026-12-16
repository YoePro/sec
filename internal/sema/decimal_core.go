package sema

import (
	"strings"

	"sec/internal/ast"
)

// Decimal core methods of decimal and decimal128 (core-library.md §§ 10.2,
// 10.4; MD-066 § 8, MD-068 § 9(2)). Normalize and the integral roundings are
// total; Rescale and RoundTo report PrecisionError, Abs OverflowError and
// Clamp RangeError. The ToInt*/ToFloat* conversions (§ 10.6) report
// ConversionError; formatting keeps its core-declared ToString overloads.

// decimalCoreParameter is one parameter of a decimal core method: the
// receiver type itself, int32 scale, or the core RoundingMode.
type decimalCoreParameter string

const (
	decimalParameterSelf     decimalCoreParameter = "self"
	decimalParameterScale    decimalCoreParameter = "scale"
	decimalParameterRounding decimalCoreParameter = "rounding"
)

// decimalCoreMethod describes one method: its required parameters, optional
// trailing parameters, the success type ("" for the receiver type) and the
// error type of a Result return ("" for a plain result).
type decimalCoreMethod struct {
	required []decimalCoreParameter
	optional []decimalCoreParameter
	result   string
	err      string
}

// decimalConversion is a ToInt*/ToFloat* conversion to result with an
// optional RoundingMode overload.
func decimalConversion(result string) decimalCoreMethod {
	return decimalCoreMethod{optional: []decimalCoreParameter{decimalParameterRounding}, result: result, err: "ConversionError"}
}

var decimalCoreMethods = map[string]decimalCoreMethod{
	"Normalize": {},
	"Floor":     {},
	"Ceiling":   {},
	"Truncate":  {},
	"Round":     {},
	"Min":       {required: []decimalCoreParameter{decimalParameterSelf}},
	"Max":       {required: []decimalCoreParameter{decimalParameterSelf}},
	"Abs":       {err: "OverflowError"},
	"Clamp":     {required: []decimalCoreParameter{decimalParameterSelf, decimalParameterSelf}, err: "RangeError"},
	"Rescale":   {required: []decimalCoreParameter{decimalParameterScale}, err: "PrecisionError"},
	"RoundTo":   {required: []decimalCoreParameter{decimalParameterScale}, optional: []decimalCoreParameter{decimalParameterRounding}, err: "PrecisionError"},
	"ToInt":     decimalConversion("int"),
	"ToInt32":   decimalConversion("int32"),
	"ToInt64":   decimalConversion("int64"),
	"ToInt128":  decimalConversion("int128"),
	"ToFloat":   decimalConversion("float"),
	"ToFloat32": decimalConversion("float32"),
	"ToFloat64": decimalConversion("float64"),
}

var decimalCoreMethodOrder = []string{
	"Normalize", "Floor", "Ceiling", "Truncate", "Round", "Min", "Max", "Abs", "Clamp", "Rescale", "RoundTo",
	"ToInt", "ToInt32", "ToInt64", "ToInt128", "ToFloat", "ToFloat32", "ToFloat64",
}

// decimalCoreReceiver reports a primitive decimal or decimal128; named and
// unit-carrying decimals keep their own identity.
func decimalCoreReceiver(typ Type) bool {
	return typ.Kind == DecimalType && !typ.Named && !typ.Declared && !hasUnitSemantics(typ)
}

func compilerKnownDecimalMembers(typ Type) []CompilerKnownMember {
	if carrier, fixed := fixedScaleDecimalCarrier(typ); fixed {
		return fixedScaleDecimalMembers(typ, carrier)
	}
	if !decimalCoreReceiver(typ) {
		return nil
	}
	prefix := "CKM-DECIMAL-"
	if typ.Name == "decimal128" {
		prefix = "CKM-DECIMAL128-"
	}
	members := make([]CompilerKnownMember, 0, len(decimalCoreMethodOrder))
	for _, name := range decimalCoreMethodOrder {
		method := decimalCoreMethods[name]
		result := typ
		if method.result != "" {
			result = builtinType(method.result)
		}
		if method.err != "" {
			result = compilerKnownResult(result, decimalCoreErrorType(method.err))
		}
		members = append(members, CompilerKnownMember{ID: prefix + strings.ToUpper(name), Name: name, Kind: CompilerKnownMethod, Result: result, Parameters: decimalCoreParameters(name, method, typ), OptionalParameters: len(method.optional)})
	}
	return members
}

// decimalCoreErrorType names a core error enum of a decimal method result;
// the call resolves it against the loaded core declaration.
func decimalCoreErrorType(name string) Type {
	if builtin, ok := sharedBuiltinTypes()[name]; ok {
		return builtin
	}
	return Type{Name: name, Kind: EnumType, Module: "core", Named: true, Declared: true, ErrorAssignable: true}
}

// inferDecimalCoreCall checks the arity and argument types of a decimal core
// method call and returns its result with the loaded core error type.
//
// For a fixed-scale named receiver (nominal) the T-producing members take
// and return nominal T and record their MD-049 § 12(7) check plan.
func (a *Analyzer) inferDecimalCoreCall(expr *ast.CallExpression, receiver Type, nominal Type, member CompilerKnownMember) (Type, expressionValue, bool) {
	method, ok := decimalCoreMethods[member.Name]
	if !ok {
		return Type{}, expressionValue{}, false
	}
	if _, fixed := fixedScaleDecimalCarrier(nominal); fixed && fixedScaleProducingMembers[member.Name] {
		receiver = nominal
		defer a.recordFixedScaleMemberPlan(expr, nominal, member.Name)
	}
	display := typeDisplayName(receiver) + "." + member.Name
	if !a.checkCompilerKnownCallArity(expr, display, len(method.required), len(method.required)+len(method.optional)) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	parameters := append(append([]decimalCoreParameter{}, method.required...), method.optional...)
	for index, argument := range expr.Arguments {
		var expected Type
		switch parameters[index] {
		case decimalParameterSelf:
			expected = receiver
		case decimalParameterScale:
			expected = builtinType("int32")
		case decimalParameterRounding:
			rounding, declared := a.types["RoundingMode"]
			if !declared {
				a.addErrorAtToken(expressionToken(argument), "%s needs the core RoundingMode type", display)
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
			}
			expected = rounding
		}
		argumentType, _ := a.inferExpressionWithExpected(argument, expected)
		if argumentType.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !sameConcreteType(expected, argumentType) && !a.canInitialize(expected, argumentType, argument) {
			a.addErrorAtToken(expressionToken(argument), "%s argument %d must be %s, got %s", display, index+1, typeDisplayName(expected), typeDisplayName(argumentType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
	}
	result := member.Result
	if method.err != "" {
		if declared, ok := a.types[method.err]; ok {
			success := receiver
			if method.result != "" {
				success = builtinType(method.result)
			}
			result = compilerKnownResult(success, declared)
		}
	}
	return a.refinedCompilerKnownType(result), expressionValue{Display: expr.String()}, true
}

// fixedScaleDecimalCarrier returns the primitive carrier of a named
// fixed-scale decimal type (MD-049 § 2), which owns the member identities.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 12(6)–12(7).
func fixedScaleDecimalCarrier(typ Type) (Type, bool) {
	if typ.Kind != DecimalType || !typ.Named || hasUnitSemantics(typ) {
		return Type{}, false
	}
	if _, fixed := fixedDecimalScaleContract(typ); !fixed {
		return Type{}, false
	}
	if typ.Name == "decimal128" || typ.Underlying == "decimal128" {
		return builtinType("decimal128"), true
	}
	return builtinType("decimal"), true
}

// fixedScaleProducingMembers are the inherited members whose result is a
// fixed-scale T (MD-049 § 12(7)); each call records a FixedScaleMemberPlan.
var fixedScaleProducingMembers = map[string]bool{
	"Floor": true, "Ceiling": true, "Truncate": true, "Round": true,
	"Abs": true, "Min": true, "Max": true, "Clamp": true,
}

// fixedScaleDecimalMembers are the core methods a fixed-scale named decimal
// T inherits: Normalize returns the carrier and Rescale/RoundTo keep
// Result[carrier, PrecisionError] (MD-049 § 12(6)); the ToInt*/ToFloat*
// conversions observe the value; Floor, Ceiling, Truncate, Round, Min and
// Max return T, Abs Result[T, OverflowError] and Clamp Result[T, RangeError]
// under the exact-grid and contract plan of § 12(7)
// (decimal_fixed_scale_members.go). The member identities stay the
// carrier's.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 12(6)–12(7);
// rules/library/core-library.md — § 10A.
func fixedScaleDecimalMembers(typ Type, carrier Type) []CompilerKnownMember {
	var members []CompilerKnownMember
	for _, member := range compilerKnownDecimalMembers(carrier) {
		if fixedScaleProducingMembers[member.Name] {
			method := decimalCoreMethods[member.Name]
			member.Parameters = decimalCoreParameters(member.Name, method, typ)
			member.Result = typ
			if method.err != "" {
				member.Result = compilerKnownResult(typ, decimalCoreErrorType(method.err))
			}
		}
		members = append(members, member)
	}
	return members
}

// decimalCoreParameters projects the same checked method descriptor into typed
// presentation parameters; tooling does not parse synthetic signature strings.
// Rules: rules/library/core-library.md — §§10.2,10.4,10.6;
// rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §9(2–3).
func decimalCoreParameters(name string, method decimalCoreMethod, receiver Type) []FunctionParameter {
	kinds := append(append([]decimalCoreParameter(nil), method.required...), method.optional...)
	parameters := make([]FunctionParameter, 0, len(kinds))
	for index, kind := range kinds {
		parameter := FunctionParameter{}
		switch kind {
		case decimalParameterSelf:
			parameter.Name, parameter.Type = "other", receiver
			if name == "Clamp" {
				if index == 0 {
					parameter.Name = "minimum"
				} else {
					parameter.Name = "maximum"
				}
			}
		case decimalParameterScale:
			parameter.Name, parameter.Type = "scale", builtinType("int32")
		case decimalParameterRounding:
			parameter.Name = "mode"
			parameter.Type = Type{Name: "RoundingMode", Module: "core", Kind: EnumType, Named: true, Declared: true}
		}
		parameters = append(parameters, parameter)
	}
	return parameters
}
