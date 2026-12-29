package semantic

import "sec/internal/ast"

// aggregateRoot is the mutable root an element or field assignment rebuilds:
// a local's storage, the captured Place of one, or a module or function-local
// static.
type aggregateRoot struct {
	typ     TypeID
	storage StorageID
	static  StaticID
	place   ValueID
}

// aggregateRootOf resolves the root of an aggregate assignment. A static
// must be mutable, a local must have mutable storage, and both must hold a
// trivially stored type; use names the assignment in a boundary.
// Rules: rules/declarations/static.md — §§ 15-16;
// rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 43, 46-47.
func (fb *functionBuilder) aggregateRootOf(root *ast.Identifier, use string) (aggregateRoot, error) {
	if static, isStatic, err := fb.staticOfIdentifier(root); isStatic {
		if err != nil {
			return aggregateRoot{}, err
		}
		if !static.Mutable || !fb.storageAllowed(static.Type) {
			return aggregateRoot{}, fb.unsupported(use+" to an immutable or non-trivial static", root.Token)
		}
		return aggregateRoot{typ: static.Type, static: static.ID}, nil
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(root)
	if !ok {
		// A receiver root such as `self.items[i]` has no local binding;
		// its element writes are a named boundary, not an internal error.
		return aggregateRoot{}, fb.unsupported(use+" through a receiver root", root.Token)
	}
	bind, ok := fb.bindings[fact.ID]
	if !ok || bind.storage == 0 && bind.capture == 0 || !bind.mutable || !fb.storageAllowed(bind.typ) {
		return aggregateRoot{}, fb.unsupported(use+" without trivial mutable root storage", root.Token)
	}
	return aggregateRoot{typ: bind.typ, storage: bind.storage, place: bind.capture}, nil
}

// loadAggregateRoot reads the whole root once.
// Rules: rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 43, 46-47.
func (fb *functionBuilder) loadAggregateRoot(root aggregateRoot, loc Location) builtValue {
	if root.static != 0 {
		return fb.result(Operation{Kind: OpStaticLoad, Static: root.static, Location: loc}, root.typ)
	}
	return fb.readBindingPlace(binding{storage: root.storage, capture: root.place, typ: root.typ}, loc)
}

// storeAggregateRoot commits the rebuilt root with exactly one store.
// Rules: rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 43, 46-47.
func (fb *functionBuilder) storeAggregateRoot(root aggregateRoot, value builtValue, loc Location) {
	if root.static != 0 {
		fb.emit(Operation{Kind: OpStaticStore, Static: root.static, Operands: []ValueID{value.id}, Location: loc})
		return
	}
	fb.writeBindingPlace(binding{storage: root.storage, capture: root.place}, value.id, loc)
}
