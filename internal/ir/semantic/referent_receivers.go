package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// observedType is the type a compiler-known member observes: the referent of
// a reference receiver, any other type itself.
// Rules: rules/memory/reference_model.md — reference-mediated Place access;
// rules/compiler/compiler_known_members.md — receiver types.
func (fb *functionBuilder) observedType(receiver ast.Expression) (sema.Type, bool) {
	typ, ok := fb.owner.analyzer.ResolvedTypeOf(receiver)
	if ok && typ.Kind == sema.ReferenceType && typ.Element != nil {
		return *typ.Element, true
	}
	return typ, ok
}

// buildObservedValue evaluates a receiver whose value a compiler-known member
// reads. A reference receiver is dereferenced once and its referent read; any
// other receiver is an ordinary expression.
// Rules: rules/memory/reference_model.md — reference-mediated Place access.
func (fb *functionBuilder) buildObservedValue(receiver ast.Expression, expected TypeID) (builtValue, error) {
	typ, ok := fb.owner.analyzer.ResolvedTypeOf(receiver)
	if !ok || typ.Kind != sema.ReferenceType {
		return fb.buildExpr(receiver, expected)
	}
	place, err := fb.referentPlace(receiver)
	if err != nil {
		return builtValue{}, err
	}
	placeType, _ := fb.owner.module.Types.Lookup(place.typ)
	return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: location(expressionToken(receiver))}, placeType.Element), nil
}

// referentPlace is the whole referent of a reference expression: a holder
// binding, a reference stored in an aggregate, or a reference a call returns.
// Rules: rules/memory/reference_model.md — reference-mediated Place access.
func (fb *functionBuilder) referentPlace(receiver ast.Expression) (builtValue, error) {
	if holder, ok := receiver.(*ast.Identifier); ok {
		place, _, _, err := fb.derefWholeHolder(holder)
		return place, err
	}
	reference, metadata, contained, err := fb.readContainedHolder(receiver)
	if err != nil {
		return builtValue{}, err
	}
	if !contained {
		if reference, err = fb.buildExpr(receiver, 0); err != nil {
			return builtValue{}, err
		}
		if metadata = fb.references[reference.id]; metadata == nil {
			return builtValue{}, fb.unsupported("member of a reference without resolved facts", expressionToken(receiver))
		}
	}
	place, _, _, err := fb.derefReference(receiver, reference, metadata, nil, sema.ReferenceValidityPolicy(metadata.Validity), sema.Place{})
	return place, err
}
