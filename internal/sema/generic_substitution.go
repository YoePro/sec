package sema

import (
	"slices"
	"strings"
)

// substituteGenericType replaces parameters in representation, element and
// callable facts while retaining each named declaration identity. Specialized
// struct fields must carry the same substitution as their enclosing arguments.
// Requirement metadata belongs to each instance; unresolved summaries stay pending.
// Rules: rules/declarations/generics.md — §17 Substitution; rules/types/types.md — Named types;
// rules/compiler/monomorphization.md — §§8.2–8.3;
// rules/concurrency/cancellation.md — §24A(7),(9).
func substituteGenericType(typ Type, substitution map[string]Type) Type {
	if typ.EnumCarrier != nil {
		carrier := substituteGenericType(*typ.EnumCarrier, substitution)
		typ.EnumCarrier = &carrier
	}
	if typ.NamedBase != nil {
		base := substituteGenericType(*typ.NamedBase, substitution)
		typ.NamedBase = &base
	}
	if typ.Kind == GenericType {
		if concrete, ok := substitution[typ.Name]; ok {
			// MD-138: transporting a callable as T preserves its own contract;
			// it does not infer an effect variable or substitute inside the argument.
			concrete.FunctionRequirements = slices.Clone(concrete.FunctionRequirements)
			concrete.FunctionParameterConsuming = slices.Clone(concrete.FunctionParameterConsuming)
			return concrete
		}
		// `Wrapped[T]` of `type Wrapped[T] T` is represented by its own
		// argument; the instance keeps its nominal identity (generics.md § 5.3).
		if typ.Named && typ.Declared && len(typ.TypeArgs) > 0 {
			if representation, ok := substitution[typ.Underlying]; ok {
				typ.TypeArgs = slices.Clone(typ.TypeArgs)
				for index := range typ.TypeArgs {
					typ.TypeArgs[index] = substituteGenericType(typ.TypeArgs[index], substitution)
				}
				return genericNamedTypeWithRepresentation(typ, representation)
			}
		}
		return typ
	}
	if typ.Kind == FunctionType || typ.Kind == ForeignFunctionType {
		typ = substituteCallableSignature(typ, substitution)
	}
	if len(typ.TypeArgs) > 0 {
		out := typ
		out.TypeArgs = make([]Type, 0, len(typ.TypeArgs))
		for _, arg := range typ.TypeArgs {
			out.TypeArgs = append(out.TypeArgs, substituteGenericType(arg, substitution))
		}
		// An interface's finite requirements belong to the substituted instance
		// too: Reader[T] carried by Host[int] must require Read(int), not Read(T).
		// Rules: rules/declarations/generics.md — §§14,22;
		// rules/declarations/interfaces.md — §§6,9.
		out.InterfaceMethods = append([]Function(nil), typ.InterfaceMethods...)
		for index := range out.InterfaceMethods {
			method := &out.InterfaceMethods[index]
			method.ExecutionRequirements = slices.Clone(method.ExecutionRequirements)
			method.Parameters = append([]FunctionParameter(nil), method.Parameters...)
			for parameter := range method.Parameters {
				method.Parameters[parameter].Type = substituteGenericType(method.Parameters[parameter].Type, substitution)
			}
			method.ReturnType = substituteGenericType(method.ReturnType, substitution)
		}
		substituteGenericMemberSurface(&out, typ, substitution)
		out.Implements = append([]Type(nil), typ.Implements...)
		for index := range out.Implements {
			out.Implements[index] = substituteGenericType(out.Implements[index], substitution)
		}
		// Fields belong to the resolved instance, not to its old template
		// arguments. Copy the slice so one specialization cannot mutate another.
		out.Fields = append([]StructField(nil), typ.Fields...)
		for index := range out.Fields {
			out.Fields[index].Type = substituteGenericType(out.Fields[index].Type, substitution)
		}
		// Variant payloads belong to the instance in the same way, so a
		// forwarded Option[T] matches with a concrete payload.
		out.UnionVariants = append([]UnionVariant(nil), typ.UnionVariants...)
		for index := range out.UnionVariants {
			variant := &out.UnionVariants[index]
			if variant.Payload != nil {
				payload := substituteGenericType(*variant.Payload, substitution)
				variant.Payload = &payload
			}
			variant.PayloadFields = append([]StructField(nil), variant.PayloadFields...)
			for field := range variant.PayloadFields {
				variant.PayloadFields[field].Type = substituteGenericType(variant.PayloadFields[field].Type, substitution)
			}
		}
		return out
	}
	if typ.Element != nil {
		out := typ
		element := substituteGenericType(*typ.Element, substitution)
		out.Element = &element
		// An unnamed array is spelled by its element: T[2] with T=int is the
		// one type int[2] (monomorphization.md § 8.1).
		if typ.Kind == ArrayType && !typ.Named {
			if suffix, spelled := strings.CutPrefix(typ.Name, typeDisplayName(*typ.Element)); spelled && strings.HasPrefix(suffix, "[") {
				out.Name = typeDisplayName(element) + suffix
			}
		}
		return out
	}

	return typ
}

// substituteCallableSignature substitutes the parameters and result of a
// function type and keeps its name, capability, modes and requirements.
// Rules: rules/declarations/generics.md — §§ 5.3, 17; rules/types/types.md — Function types.
func substituteCallableSignature(typ Type, substitution map[string]Type) Type {
	out := typ
	out.FunctionRequirements = slices.Clone(typ.FunctionRequirements)
	out.FunctionParameterConsuming = slices.Clone(typ.FunctionParameterConsuming)
	out.FunctionParameterTypes = make([]Type, 0, len(typ.FunctionParameterTypes))
	for _, param := range typ.FunctionParameterTypes {
		out.FunctionParameterTypes = append(out.FunctionParameterTypes, substituteGenericType(param, substitution))
	}
	if typ.FunctionReturnType != nil {
		returnType := substituteGenericType(*typ.FunctionReturnType, substitution)
		out.FunctionReturnType = &returnType
	}
	if typ.Kind == ForeignFunctionType && !typ.Named {
		// The unnamed C function type is spelled by its signature.
		out.Name = foreignFunctionTypeName(out)
	}
	return out
}

// SubstituteGenericType applies one canonical simultaneous substitution to a
// resolved type, for consumers that specialize a typed generic template.
// Rules: rules/compiler/monomorphization.md — §§ 8.1–8.3.
func SubstituteGenericType(typ Type, substitution map[string]Type) Type {
	return substituteGenericType(typ, substitution)
}

// GenericTypeParameters returns the ordered generic parameters of a generic
// type declaration, or nil. A method template's receiver type carries only the
// declaration name, so a specializing consumer needs this order to build the
// instance its substitution selects (`Box` with T=int is `Box[int]`).
// Rules: rules/compiler/monomorphization.md — §§ 8.2, 9.3.
func (a *Analyzer) GenericTypeParameters(name string) []string {
	if a == nil {
		return nil
	}
	if typ, ok := a.types[name]; ok {
		return append([]string(nil), typ.GenericParameters...)
	}
	return nil
}
