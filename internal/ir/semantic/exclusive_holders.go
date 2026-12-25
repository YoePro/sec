package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// An aggregate that stores a mutable slice only moves, although it has nothing
// to destroy: it needs no cleanup registration, but its storage is never
// loaded as a copy.
//
// Rules:
//   - rules/memory/copy_move.md — §§ 4.1-4.4
//   - rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 39, 114

// moveExclusiveHolder moves such an aggregate as a whole out of the mutable
// local that holds it. Sema makes the local unavailable.
// Rules: rules/memory/copy_move.md — §§ 4.1-4.4; rules/mlir/packages/sec-mlir-dialect_package17.md — § 54.
func (fb *functionBuilder) moveExclusiveHolder(identifier *ast.Identifier) (builtValue, error) {
	plan, planned := fb.owner.analyzer.ResolvedTransferPlanOf(identifier)
	if !planned || plan.Action != sema.TransferMove {
		return builtValue{}, fb.unsupported("whole-value read of a local that holds a mutable slice", identifier.Token)
	}
	place, _, err := fb.bindingRootPlace(identifier)
	if err != nil {
		return builtValue{}, err
	}
	typ, _ := fb.owner.module.Types.Lookup(place.typ)
	return fb.result(Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{place.id}, Ownership: &OwnershipFacts{}, Location: location(identifier.Token)}, typ.Element), nil
}

// readBesideExclusiveField reads a copyable stored field of such an aggregate
// in place. It reports false for any other owner.
// Rules: rules/memory/copy_move.md — §§ 4.1-4.4; rules/mlir/packages/sec-mlir-dialect_package15.md — § 44.
func (fb *functionBuilder) readBesideExclusiveField(member *ast.MemberExpression, typeID TypeID) (builtValue, bool, error) {
	root, steps := referencePath(member)
	if root == nil || !fb.owner.lowersOwnership() {
		return builtValue{}, false, nil
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(root)
	if !ok {
		return builtValue{}, false, nil
	}
	held, ok := fb.bindings[fact.ID]
	if !ok || held.storage == 0 || !containsOwnedMutableSlice(fb.owner.module, held.typ) {
		return builtValue{}, false, nil
	}
	resolved, ok := fb.owner.analyzer.ResolvedPlaceOf(member)
	if !ok {
		return builtValue{}, true, fb.unsupported("field read without a resolved Place", member.Token)
	}
	place, mutable, err := fb.bindingRootPlace(root)
	if err != nil {
		return builtValue{}, true, err
	}
	place, err = fb.projectPlace(steps, resolved.Projections, place, mutable, placeMetadataOf(resolved))
	if err != nil {
		return builtValue{}, true, err
	}
	return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: location(member.Token)}, typeID), true, nil
}
