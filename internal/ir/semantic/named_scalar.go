package semantic

import "sec/internal/sema"

// internNamedScalar retains nominal source identity over the resolved base
// type. Reconstructing scalar width from the declared name loses native-width
// and fixed-width facts, particularly for int/uint derivations.
// Rules: rules/types/types.md — Named types, "int and uint";
// rules/compiler/semantic_ir.md — nominal type identity;
// rules/memory/layout.md — §18(1–3).
func (b *builder) internNamedScalar(t sema.Type) (TypeID, error) {
	// A constrained named type is represented by its nominal identity; its
	// values are created only by checked conversions (named_contract_conversion.go)
	// or compile-time proven constants, and operators producing it stay a
	// boundary (contracts.md §§ 12, 13.1). A named quantity such as
	// `type Length float64<m>` is a nominal type over its unnamed quantity, so
	// the unit facts stay with that base (semantic_ir.md § 20(1)-(3)).
	underlying, found := b.analyzer.Types()[t.Underlying]
	if t.NamedBase != nil {
		underlying, found = *t.NamedBase, true
	} else if isQuantitySemaType(t) {
		underlying, found = sema.UnnamedQuantity(t), true
	} else if t.Kind == sema.FunctionType && t.FunctionReturnType != nil {
		// A detached type argument keeps the whole signature with the name.
		underlying, found = callableCarrier(t), true
	}
	if !found || t.Underlying == t.Name {
		return 0, &UnsupportedFeatureError{Feature: "unresolved scalar base for " + t.Name, Package: b.maxPackage}
	}
	baseID, err := b.internType(underlying)
	if err != nil {
		return 0, err
	}
	module, identity := b.semanticIdentity(t)
	args := make([]TypeID, 0, len(t.TypeArgs))
	if !t.FixedNamedArguments {
		for _, argument := range t.TypeArgs {
			id, err := b.internType(argument)
			if err != nil {
				return 0, err
			}
			args = append(args, id)
		}
	}
	named := Type{Kind: TypeNamed, Name: t.Name, Module: module, Identity: identity, Base: baseID, TypeArgs: args}
	contracts, err := namedContractFacts(t)
	if err != nil {
		return 0, &UnsupportedFeatureError{Feature: err.Error(), Package: b.maxPackage}
	}
	named.Contracts = contracts
	// MD-049: the frozen fixed scale travels with the nominal type.
	if scale, fixed := sema.FixedDecimalScaleContractOf(t); fixed {
		facts := &DecimalScaleFacts{Scale: scale.Value, Origin: "explicit"}
		switch {
		case scale.Owner != "" && scale.Owner != t.Name:
			facts.Origin = "inherited"
		case scale.Inferred:
			facts.Origin, facts.Preferred, facts.Limit = "inferred", scale.Preferred, scale.Limit
		}
		named.FixedScale = facts
	}
	id := b.module.Types.Intern(named)
	b.installNamedContractOrigins(t, id)
	return id, nil
}
