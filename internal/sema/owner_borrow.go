package sema

// ownerBorrowMembers are the compiler-known Owner[T] access members. Each is
// an ordinary receiver method whose returned reference has the receiver as
// its origin, so the shared call, borrow, lifetime and availability analyses
// decide their legality exactly as for a source method returning a reference
// to its whole receiver: Borrow takes a shared receiver borrow and returns
// ref T; BorrowMut takes an exclusive mutable receiver borrow and returns
// ref mut T. Neither grants ownership, storage reclamation or an Arena
// controller borrow; conflicting moves, Take, destruction and borrows are
// rejected by the ordinary rules while the returned reference is live.
//
// Rules:
//   - rules/memory/owner.md — §§6(2), 6(5), 9(1)–(2)
//   - rules/memory/borrowing.md — Amendment Owner
//   - rules/compiler/compiler_known_members.md — Amendment Owner
func ownerBorrowMembers() []Function {
	payload := Type{Name: "T", Kind: GenericType}
	member := func(name, id string, mutable bool) Function {
		element := payload
		return Function{
			Name:                  name,
			Module:                "core",
			CompilerKnownID:       id,
			ImplTarget:            "Owner",
			ReceiverMutable:       mutable,
			ReturnType:            Type{Name: referenceTypeName(element, mutable), Kind: ReferenceType, Element: &element, ReferenceMutable: mutable},
			ReturnOrigin:          localOriginWithPlaces(localReferenceOrigin{Name: "self", Mutable: mutable}, []Place{{Root: "$receiver", Addressable: true, Mutable: mutable}}),
			HasReturnOrigin:       true,
			ExecutionRequirements: []string{},
			AllocationEffect:      AllocationEffectNone,
		}
	}
	return []Function{
		member("Borrow", "CKM-OWNER-BORROW", false),
		member("BorrowMut", "CKM-OWNER-BORROW-MUT", true),
	}
}

// ownerTransferMembers are the static consuming Owner[T] members. Commit
// consumes a prepared reservation and an already initialized T and returns
// the Owner infallibly, without allocating or calling T.init; Take consumes
// an Owner and returns its payload with its destruction obligation and
// contained dependencies, without allocating. Both are ordinary static
// methods with consuming parameters, so call-entry transfer, explicit `<-`
// for reusable named sources, availability and the existing move
// restrictions (borrowed, volatile/MMIO or otherwise non-relocatable
// sources) decide every call; no acceptance-based or outcome-dependent move
// exception exists.
//
// Rules:
//   - rules/memory/owner.md — §§5(3)–(4), 6(1), 6(6), 9(1)–(2)
//   - rules/memory/ownership.md — Amendment Owner, §§13–14
//   - rules/compiler/compiler_known_members.md — Amendment Owner
func ownerTransferMembers() []Function {
	payload := Type{Name: "T", Kind: GenericType}
	carrier := func(name string) Type {
		typ := builtinOwnerType(name)
		typ.TypeArgs = []Type{payload}
		typ.GenericParameters = nil
		return typ
	}
	member := func(name, id string, parameters []FunctionParameter, result Type) Function {
		return Function{
			Name:                  name,
			Module:                "core",
			CompilerKnownID:       id,
			ImplTarget:            "Owner",
			Static:                true,
			Parameters:            parameters,
			ReturnType:            result,
			ExecutionRequirements: []string{},
			AllocationEffect:      AllocationEffectNone,
		}
	}
	return []Function{
		member("Commit", "CKM-OWNER-COMMIT", []FunctionParameter{
			{Name: "prepared", Type: carrier("PreparedOwner"), Consuming: true},
			{Name: "value", Type: payload, Consuming: true},
		}, carrier("Owner")),
		member("Take", "CKM-OWNER-TAKE", []FunctionParameter{
			{Name: "owner", Type: carrier("Owner"), Consuming: true},
		}, payload),
	}
}

// registerOwnerBorrowMembers installs the compiler-known Owner[T] members.
// Rules: rules/memory/owner.md — §9(1)–(2).
func (a *Analyzer) registerOwnerBorrowMembers() {
	for _, member := range append(ownerBorrowMembers(), ownerTransferMembers()...) {
		a.functions["Owner."+member.Name] = []Function{member}
	}
}
