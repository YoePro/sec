package sema

// builtinOwnerCreationErrorType defines the compiler-known storage/initializer
// failure distinction without widening the initializer's typed error payload.
// An AllocationError returned by the initializer is still Initialization(E).
// Generic instantiation and ordinary union ownership rules substitute E.
// Rules: rules/memory/owner.md — §9(3)-(4);
// rules/errors/errorhandling.md — Amendment OwnerCreationError (2026-12-01), §3.5.
func builtinOwnerCreationErrorType(allocationError Type) Type {
	allocationError = semanticSnapshotType(allocationError)
	parameter := Type{Name: "E", Kind: GenericType, ErrorAssignable: true}
	return Type{
		Name: "OwnerCreationError", Module: "core", Kind: UnionType,
		Named: true, Declared: true, Intrinsic: true, ErrorAssignable: true,
		Underlying: "union", GenericParameters: []string{"E"},
		GenericConstraints: []GenericConstraint{{Parameter: "E", Interface: Type{Name: "error", Kind: ErrorRootType}}},
		UnionVariants: []UnionVariant{
			{Name: "Allocation", Payload: &allocationError},
			{Name: "Initialization", Payload: &parameter},
		},
	}
}
