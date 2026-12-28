package sema

import (
	"math/big"

	"sec/internal/layout"
)

// ResolvedLayoutFact is the published layout of one semantic type under the
// analyzer's selected plan: the requirement identity it was resolved from,
// the plan key and the detached resolver record (P24-31). Semantic IR copies
// it into its layout table; it never re-runs Sema to obtain it.
type ResolvedLayoutFact struct {
	Requirement string
	Plan        layout.CompilationPlanLayoutKey
	Layout      layout.ResolvedLayout
	// Padding and Validity are the padding and representation-validity
	// records of a complete layout (P24-28/29); nil otherwise.
	Padding  *layout.ResolvedPadding
	Validity *layout.ResolvedValidity
	// ElementStride is the element stride of a complete fixed-array layout
	// (layout.md § 9); nil otherwise.
	ElementStride *big.Int
	// FieldSizes are the byte sizes of a complete struct layout's fields in
	// declaration order, so non-overlap is checkable without re-deriving a
	// field layout (package24 § 43); nil when any field size is unknown.
	FieldSizes []*big.Int
}

// ResolvedLayoutFactOf resolves typ under the analyzer's selected plan. It
// reports false without a selected plan; an incomplete, invalid or
// unsupported layout is returned with its state and missing facts, never a
// guessed size.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 31;
// rules/memory/layout.md — § 5(5);
// rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 26, 27.
func (a *Analyzer) ResolvedLayoutFactOf(typ Type) (ResolvedLayoutFact, bool) {
	if a == nil {
		return ResolvedLayoutFact{}, false
	}
	model := a.parameterCostModel()
	if model.resolver == nil {
		return ResolvedLayoutFact{}, false
	}
	return a.resolvedLayoutFact(model.resolver, a.LayoutRequirementOf(typ)), true
}

// ResolvedReferenceLayoutFactOf resolves a safe reference or slice type with
// the representation policy layout.SelectReferencePolicy chooses from the
// reference facts Semantic IR recorded for one operation (P24-24). An
// unselectable reference stays unsupported with the missing fact.
// Rules: rules/memory/layout.md — §§ 21(6), 22(5)–(6);
// rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 19, 31.
func (a *Analyzer) ResolvedReferenceLayoutFactOf(typ Type, facts layout.ReferenceRepresentationFacts) (ResolvedLayoutFact, bool) {
	if a == nil {
		return ResolvedLayoutFact{}, false
	}
	model := a.parameterCostModel()
	if model.resolver == nil {
		return ResolvedLayoutFact{}, false
	}
	requirement := a.LayoutRequirementOf(typ)
	if requirement.Kind == layout.LayoutDescriptor && (requirement.Descriptor == "reference" || requirement.Descriptor == "interface-view" || requirement.Descriptor == "slice") {
		requirement.ReferencePolicy, _ = layout.SelectReferencePolicy(facts)
	}
	return a.resolvedLayoutFact(model.resolver, requirement), true
}

// resolvedLayoutFact resolves one requirement and attaches the padding and
// validity records of a complete layout.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 26, 27, 31.
func (a *Analyzer) resolvedLayoutFact(resolver *layout.Resolver, requirement layout.LayoutRequirement) ResolvedLayoutFact {
	resolved := resolver.Resolve(requirement)
	fact := ResolvedLayoutFact{Requirement: requirement.TypeIdentity, Plan: resolver.Key(), Layout: resolved}
	if resolved.Complete() {
		if padding, err := resolver.PaddingOf(resolved.ID); err == nil {
			fact.Padding = &padding
		}
		if validity, err := resolver.ValidityOf(resolved.ID); err == nil {
			fact.Validity = &validity
		}
		if resolved.Kind == layout.LayoutStruct {
			fact.FieldSizes = fieldSizesOf(resolver, resolved)
		}
		if resolved.Kind == layout.LayoutArray || resolved.Kind == layout.LayoutNamed {
			// AlignUp(Size(T), Align(T)), zero for a zero-sized element; it
			// exists for N = 0 too, which still has no element address.
			if element, ok := resolver.Layout(resolved.Element); ok && element.Complete() && element.SizeBytes != nil && element.AlignBytes != nil && element.AlignBytes.Sign() > 0 {
				stride := new(big.Int)
				if element.SizeBytes.Sign() != 0 {
					stride.Add(element.SizeBytes, new(big.Int).Sub(element.AlignBytes, big.NewInt(1)))
					stride.Div(stride, element.AlignBytes)
					stride.Mul(stride, element.AlignBytes)
				}
				fact.ElementStride = stride
			}
		}
	}
	return fact
}

// fieldSizesOf returns the sizes of every field of a complete struct layout
// from the resolver's own field layouts, or nil when one is not complete.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 43.
func fieldSizesOf(resolver *layout.Resolver, resolved layout.ResolvedLayout) []*big.Int {
	sizes := make([]*big.Int, 0, len(resolved.Fields))
	for _, field := range resolved.Fields {
		fieldLayout, ok := resolver.Layout(field.Layout)
		if !ok || !fieldLayout.Complete() || fieldLayout.SizeBytes == nil {
			return nil
		}
		sizes = append(sizes, new(big.Int).Set(fieldLayout.SizeBytes))
	}
	return sizes
}
