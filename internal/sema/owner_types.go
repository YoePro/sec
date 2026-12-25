package sema

import (
	"fmt"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// builtinOwnerType reserves the opaque, non-null, move-only ownership or
// reservation carrier. Its fields and representation are not source constructs.
// Rules: rules/memory/owner.md — §§2-3,4(5),9(1),(6) (Sec 0.1.1).
func builtinOwnerType(name string) Type {
	return Type{Name: name, Module: "core", Kind: StructType, Named: true, Declared: true, Intrinsic: true,
		GenericParameters: []string{"T"}, ExplicitlyNonCopyable: true, NoCopyPolicyOrigin: name}
}

// ownerCarrierType recognizes canonical carriers and named derivations without
// mistaking a borrowed reference to an Owner for an owned carrier.
// Rules: rules/memory/owner.md — §§2-3; rules/types/types.md — Named types.
func ownerCarrierType(typ Type) (Type, bool) {
	seen := map[*Type]bool{}
	for typ.NamedBase != nil {
		if seen[typ.NamedBase] {
			return Type{}, false
		}
		seen[typ.NamedBase] = true
		typ = *typ.NamedBase
	}
	return typ, typ.Kind == StructType && typ.Intrinsic && typ.Module == "core" && (typ.Name == "Owner" || typ.Name == "PreparedOwner")
}

type ownerPayloadRequirement struct {
	carrier Type
	source  lexer.Token
}

// validateOwnerPayloadTypes rejects immediate safe-reference payloads, including
// nested instantiations and callable signatures. A lawful aggregate containing
// borrowed fields stays admissible. Symbolic payloads become specialization
// obligations; this validation does not infer a storage representation.
// Rules: rules/memory/owner.md — §3(4)-(5),§9(6);
// rules/declarations/generics.md — specialization validity.
func (a *Analyzer) validateOwnerPayloadTypes(token lexer.Token, typ Type) bool {
	seen := map[string]bool{}
	var visit func(Type) bool
	visit = func(value Type) bool {
		key := canonicalTypeIdentity(value)
		if seen[key] {
			return true
		}
		seen[key] = true
		if carrier, ok := ownerCarrierType(value); ok && len(carrier.TypeArgs) == 1 {
			payload := carrier.TypeArgs[0]
			if failure := ownerPayloadFailure(payload); failure != "" {
				a.addErrorAtTokenWithMetadata(token, diagnostics.InvalidOwnerType,
					"Own an ordinarily storable value; borrow it with ref/ref mut without wrapping that reference in Owner or PreparedOwner. Aggregates with borrowed fields retain their ordinary lifetime restrictions.",
					"%s %s %s", carrier.Name, failure, typeDisplayName(payload))
				return false
			}
			if typeMentionsGenericParameter(payload) && !a.summaryPass && validDefinitionToken(a.currentFunctionMetadata.Token) {
				if a.ownerPayloadRequirements == nil {
					a.ownerPayloadRequirements = map[sourceTokenKey][]ownerPayloadRequirement{}
				}
				key := sourceTokenLocation(a.currentFunctionMetadata.Token)
				duplicate := false
				for _, r := range a.ownerPayloadRequirements[key] {
					if sameSourceToken(r.source, token) && sameConcreteType(r.carrier, carrier) {
						duplicate = true
						break
					}
				}
				if !duplicate {
					a.ownerPayloadRequirements[key] = append(a.ownerPayloadRequirements[key], ownerPayloadRequirement{carrier, token})
				}
			}
		}
		if value.NamedBase != nil && !visit(*value.NamedBase) {
			return false
		}
		if value.Element != nil && !visit(*value.Element) {
			return false
		}
		for _, arg := range value.TypeArgs {
			if !visit(arg) {
				return false
			}
		}
		for _, field := range value.Fields {
			if !visit(field.Type) {
				return false
			}
		}
		for _, v := range value.UnionVariants {
			if v.Payload != nil && !visit(*v.Payload) {
				return false
			}
			for _, f := range v.PayloadFields {
				if !visit(f.Type) {
					return false
				}
			}
		}
		for _, p := range value.FunctionParameterTypes {
			if !visit(p) {
				return false
			}
		}
		if value.FunctionReturnType != nil && !visit(*value.FunctionReturnType) {
			return false
		}
		return true
	}
	return visit(typ)
}

// validateOwnerGenericRequirements checks symbolic body/signature uses on the
// canonical finite concrete-specialization walk, including forwarded calls.
// Rules: rules/memory/owner.md — §3(4); rules/compiler/monomorphization.md — §§6-7.
func (a *Analyzer) validateOwnerGenericRequirements() {
	reported := map[string]bool{}
	a.walkConcreteGenericRequirements(func(demand concreteGenericRequirement) {
		template, substitution, call := demand.template, demand.substitution, demand.call
		for _, r := range a.ownerPayloadRequirements[template] {
			concrete := substituteGenericType(r.carrier, substitution)
			carrier, ok := ownerCarrierType(concrete)
			if !ok || len(carrier.TypeArgs) != 1 || ownerPayloadFailure(carrier.TypeArgs[0]) == "" {
				continue
			}
			key := fmt.Sprintf("%v:%v:%s", sourceTokenLocation(call), sourceTokenLocation(r.source), typeDisplayName(concrete))
			if reported[key] {
				continue
			}
			reported[key] = true
			before := len(a.errors)
			a.addErrorAtTokenWithMetadataAndPrevious(call, r.source, diagnostics.InvalidOwnerType,
				"Choose an owned payload type; a generic specialization cannot turn a borrowed reference into ownership.",
				"%s %s %s in this specialization", carrier.Name, ownerPayloadFailure(carrier.TypeArgs[0]), typeDisplayName(carrier.TypeArgs[0]))
			a.attachInstantiationTrace(before, demand.trace)
		}
	})
}

// reportOwnerConstruction rejects forged owner/reservation carriers, including
// aliases; only the separately validated producing operations may issue one.
// Rules: rules/memory/owner.md — §§2(6),3,4(5),5(1),9(1).
func (a *Analyzer) reportOwnerConstruction(token lexer.Token, typ Type) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.InvalidOwnerType,
		"Owner and PreparedOwner are issued only by their approved storage operations; references, raw pointers and empty struct syntax do not establish ownership or reservation provenance.",
		"%s is opaque and has no user constructor or reference/pointer conversion", typeDisplayName(typ))
}

// ownerPayloadFailure enforces ordinary sized-value eligibility in addition to
// the explicit direct-reference exclusion. Symbolic T remains deferred.
// Rules: rules/memory/owner.md — §3(4)-(5); rules/types/types.md — §§7,8.1.
func ownerPayloadFailure(payload Type) string {
	switch payload.Kind {
	case ReferenceType:
		return "cannot own the immediate safe-reference type"
	case VoidType, NeverType, InterfaceType, GenericTypePackType, VariadicPackType:
		return "requires an ordinary storable payload, not"
	default:
		return ""
	}
}

// isOwnerCarrier is the opaque lifetime-classification predicate, independent
// of payload layout or source construction availability.
// Rules: rules/memory/owner.md — §§2-4.
func isOwnerCarrier(typ Type) bool { _, ok := ownerCarrierType(typ); return ok }
