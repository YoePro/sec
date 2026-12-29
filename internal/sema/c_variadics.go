package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// DeclaredParameters are the parameters a function's source declaration
// writes: the extra arguments of one C variadic call are not among them.
// Rules: rules/platform/ffi.md — §§ 26–27.
func DeclaredParameters(function Function) []FunctionParameter {
	return function.Parameters[:len(function.Parameters)-function.CVariadicArguments]
}

// validateCVariadicDeclaration checks a declaration with a bare final `...`:
// the fixed signature cannot express every caller obligation, so it must be
// unsafe extern. It needs no fixed parameter before the marker (C23; owner
// decision 2026-12-22).
// Rules: rules/platform/ffi.md — §§ 26, 51–53.
func (a *Analyzer) validateCVariadicDeclaration(function Function, declaration *ast.FunctionDeclaration) {
	if !function.CVariadic || declaration == nil || declaration.CVariadic == nil {
		return
	}
	if !function.Unsafe {
		a.addErrorAtTokenWithMetadata(*declaration.CVariadic, diagnostics.IllegalForeignType,
			"Write `unsafe extern \"C\" fn`: the caller must match the callee's own protocol for the extra arguments.",
			"C variadic declaration must be unsafe extern")
	}
}

// cVariadicArgumentProblem says why one value cannot be an extra argument of
// a C variadic call, or is empty.
// Rules: rules/platform/ffi.md — § 27; rules/platform/abi.md — § 24.
func (a *Analyzer) cVariadicArgumentProblem(typ Type) (problem, help string) {
	switch {
	case isForeignCScalar(typ), isNullablePointerType(typ):
		return "", ""
	case typ.Kind == ReferenceType:
		return "references are not passed through C varargs", "Pass the RawPtr[T] the foreign protocol expects."
	case typ.Kind == IntType, typ.Kind == UintType, typ.Kind == FloatType, typ.Kind == BoolType, typ.Kind == CharType, typ.Kind == RuneType, typ.Kind == DecimalType, typ.Kind == EnumType:
		return "a Sec scalar has no C type of its own", "Convert it explicitly to the C type the callee reads, for example c::int(value) or c::double(value)."
	}
	verdict := a.foreignTypeLegality(typ, foreignParameterByValue)
	if verdict.legal {
		return "the type has no variadic classification in the active C ABI model", "Pass a c:: scalar or a RawPtr[T]."
	}
	return verdict.reason, verdict.help
}

// acceptCVariadicArguments returns the function one variadic call resolves to:
// the declaration followed by one by-value parameter for every extra
// argument, whose type is the argument's own C type. With report it explains
// the first argument that is not already C-ABI-representable.
// Rules: rules/platform/ffi.md — §§ 27, 52–53.
func (a *Analyzer) acceptCVariadicArguments(function Function, arguments []ast.Expression, types []Type, spreads []bool, report bool) (Function, bool) {
	fixed := len(function.Parameters)
	accepted := function
	accepted.Parameters = append([]FunctionParameter(nil), function.Parameters...)
	for index := fixed; index < len(arguments); index++ {
		argument, typ := arguments[index], types[index]
		problem, help := "", ""
		switch {
		case index < len(spreads) && spreads[index]:
			problem, help = "Sec spread does not apply to C varargs", "Pass each value on its own with its C type."
		case a.isNullSentinel(argument):
			problem, help = "an untyped null has no target pointer type here", "Name the pointer type first, for example with a typed RawPtr[T] constant."
		case a.deferredContextualArguments[argument]:
			problem, help = "the argument needs a parameter type to take its own type from", "Give the value its C type before the call."
		case typ.Kind == InvalidType:
			return function, false
		default:
			problem, help = a.cVariadicArgumentProblem(typ)
		}
		if problem != "" {
			if report {
				shown := typeDisplayName(typ)
				if a.isNullSentinel(argument) {
					shown = "null"
				}
				a.addErrorAtTokenWithMetadata(expressionToken(argument), diagnostics.IllegalForeignType, help,
					"C variadic argument is not ABI-representable: argument %d to %s is %s; %s", index+1, function.Name, shown, problem)
			}
			return function, false
		}
		accepted.Parameters = append(accepted.Parameters, FunctionParameter{Type: typ, Token: function.Token})
	}
	accepted.CVariadicArguments = len(arguments) - fixed
	return accepted, true
}

// CVarArgPromotion is the C default argument promotion of one extra argument:
// its name and the type it has afterwards. A value that is not promoted keeps
// its type and has no name.
// Rules: rules/platform/ffi.md — § 27; rules/platform/abi.md — § 24.
func (a *Analyzer) CVarArgPromotion(typ Type) (Type, string) {
	if !isForeignCScalar(typ) {
		return typ, ""
	}
	switch typ.Name {
	case "c::float":
		return a.types["c::double"], "float-to-double"
	case "c::bool", "c::char", "c::schar", "c::uchar", "c::short", "c::ushort":
	default:
		return typ, ""
	}
	target := a.types["c::int"]
	if typ.Kind != UintType {
		if typ.Kind == BoolType {
			return target, "bool-to-int"
		}
		return target, "signed-to-int"
	}
	if typ.BitWidth >= target.BitWidth {
		return a.types["c::uint"], "unsigned-to-uint"
	}
	return target, "unsigned-to-int"
}
