package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// What Sema knows about a raw address constrains every reference formed from
// it: the known originating Place is borrowed like any other, and a known
// numeric address must be non-null and aligned.
//
// Rules:
//   - rules/memory/raw_pointers.md — §§ 18(2)-(5), 18A(4)-(5), 23(5)-(7), 24(7), 34(2)
//   - rules/memory/reference_model.md — § 51(4)-(5)

// rawPointerKnowledge is what Sema has proven about one raw address value. It
// follows the value through immutable or never-changed bindings, conversions
// and pointer arithmetic; an absent fact is unknown, never proven valid.
// Rules: rules/memory/raw_pointers.md — §§ 14(10)-(12), 24(3)-(4), 32.
type rawPointerKnowledge struct {
	// Origin is the storage the address was taken from.
	Origin *Place
	// Count and Index place the address among the elements of a fixed array,
	// or in a whole variable as its only element. Index is nil after dynamic
	// arithmetic, Count when the extent is unknown.
	Count, Index *big.Int
	// Reinterpreted marks an address viewed as another pointee type, whose
	// arithmetic no longer steps over the origin's elements.
	Reinterpreted bool
	// Address is a numeric address known at compile time.
	Address *big.Int
	// Arena is the domain epoch the addressed storage belongs to.
	Arena *ReferenceOriginAlternative
	// Parameter is the call argument (or receiver) the address was passed as,
	// known only inside the callee.
	Parameter string
	// Ended names callee storage that was gone when the address was returned.
	Ended     string
	EndedFrom lexer.Token
}

// rawPointerKnowledgeOf derives the facts of a pointer expression.
// Rules: rules/memory/raw_pointers.md — §§ 9-10, 14, 17(7)-(9), 24(3).
func (a *Analyzer) rawPointerKnowledgeOf(pointer ast.Expression) (rawPointerKnowledge, bool) {
	switch pointer := pointer.(type) {
	case *ast.Identifier:
		if a.isNullSentinel(pointer) {
			return rawPointerKnowledge{Address: new(big.Int)}, true
		}
		symbol, ok := a.symbols.lookup(pointer.Value)
		if ok && symbol.Parameter && symbol.RawPointer == nil && a.currentStableBindings[pointer.Value] {
			root, formal := a.symbolicFunctionOriginRoot(pointer.Value)
			return rawPointerKnowledge{Parameter: root}, formal && symbol.Type.Kind == RawPtrType
		}
		if !ok || symbol.RawPointer == nil || !a.rawPointerBindingKeepsFacts(symbol) {
			return rawPointerKnowledge{}, false
		}
		return *symbol.RawPointer, true
	case *ast.MemberExpression:
		if known, stored := a.storedRawPointerKnowledge(pointer); stored {
			return known, true
		}
		return a.addressOfPlaceKnowledge(pointer)
	case *ast.IndexExpression:
		return a.storedRawPointerKnowledge(pointer)
	case *ast.ConversionExpression:
		return a.convertedRawPointerKnowledge(pointer, pointer.Value)
	case *ast.CallExpression:
		if known, summarized := a.rawAddressCalls[pointer]; summarized {
			return known, true
		}
		if len(pointer.Arguments) != 1 || a.expressionTypes[pointer].Kind != RawPtrType {
			return rawPointerKnowledge{}, false
		}
		// `RawPtr[T](address)` is written as a call of the type.
		if a.expressionNamesType(pointer.Callee) {
			return a.convertedRawPointerKnowledge(pointer, pointer.Arguments[0])
		}
		member, ok := pointer.Callee.(*ast.MemberExpression)
		if !ok || member.Property == nil || member.Property.Value != "Offset" && member.Property.Value != "AddBytes" {
			return rawPointerKnowledge{}, false
		}
		base, known := a.rawPointerKnowledgeOf(member.Object)
		if !known {
			return rawPointerKnowledge{}, false
		}
		return a.movedRawPointerKnowledge(base, a.expressionTypes[pointer], pointer.Arguments[0])
	}
	return rawPointerKnowledge{}, false
}

// rawPointerBindingKeepsFacts reports a binding whose address cannot change
// after its initialization.
// Rules: rules/memory/raw_pointers.md — § 24(3)-(4).
func (a *Analyzer) rawPointerBindingKeepsFacts(symbol Symbol) bool {
	return !symbol.Volatile && (!symbol.Mutable || a.currentStableBindings[symbol.Name] && !(a.callableReceivers[symbol.Name] && symbol.Type.Kind == StructType))
}

// addressOfPlaceKnowledge describes `place.Ptr`: the storage itself, or the
// referent when the place holds a reference.
// Rules: rules/memory/raw_pointers.md — § 17(7)-(9).
func (a *Analyzer) addressOfPlaceKnowledge(pointer *ast.MemberExpression) (rawPointerKnowledge, bool) {
	if pointer.Property == nil || pointer.Property.Value != "Ptr" || a.expressionTypes[pointer].Kind != RawPtrType {
		return rawPointerKnowledge{}, false
	}
	known := rawPointerKnowledge{}
	place, ok := a.resolvePlace(pointer.Object)
	if ok {
		if place.Type.Kind == ReferenceType && place.Type.Element != nil {
			place = a.canonicalDereferencePlace(pointer.Object, place, place.Type)
		}
		place = clonePlace(place)
		known.Origin = &place
	}
	stored := dereferenceType(a.expressionTypes[pointer.Object])
	if pointee := compilerKnownRawPointerElement(a.expressionTypes[pointer]); !sameConcreteType(stored, pointee) {
		// A container's pointer addresses its first element, not the container.
		if stored.Kind != ArrayType {
			known.Reinterpreted = true
		} else {
			if known.Origin != nil {
				first := appendPlaceProjection(*known.Origin, PlaceProjection{Kind: PlaceIndex, ConstantIndex: new(big.Int), Token: pointer.Property.Token})
				first.Type = pointee
				known.Origin = &first
			}
			if length, fixed := exactFixedArrayLength(stored); fixed && !a.selectsFlexibleMember(pointer.Object) {
				known.Count, known.Index = length, new(big.Int)
			}
		}
	} else if index, indexed := pointer.Object.(*ast.IndexExpression); indexed {
		if length, fixed := exactFixedArrayLength(dereferenceType(a.expressionTypes[index.Left])); fixed {
			known.Count = length
		}
		if constant, constantIndex := a.integerConstantValue(index.Index); constantIndex {
			known.Index = constant
		}
	} else if variable, named := pointer.Object.(*ast.Identifier); named && a.expressionTypes[variable].Kind != ReferenceType {
		known.Count, known.Index = big.NewInt(1), new(big.Int)
	}
	if name, token, _, storage, generation := a.referenceOriginForExpression(pointer.Object); storage == StorageOriginArena && name != "" {
		known.Arena = &ReferenceOriginAlternative{Name: name, Token: token, Storage: storage, Generation: generation}
	}
	return known, known.Origin != nil || known.Arena != nil
}

// convertedRawPointerKnowledge keeps the address and storage of a converted
// pointer, or takes the constant address of a converted integer.
// Rules: rules/memory/raw_pointers.md — §§ 9-10.
func (a *Analyzer) convertedRawPointerKnowledge(conversion, value ast.Expression) (rawPointerKnowledge, bool) {
	target := a.expressionTypes[conversion]
	if target.Kind != RawPtrType {
		return rawPointerKnowledge{}, false
	}
	source := a.expressionTypes[value]
	if source.Kind != RawPtrType {
		address, constant := a.integerConstantValue(value)
		return rawPointerKnowledge{Address: address}, constant
	}
	known, ok := a.rawPointerKnowledgeOf(value)
	if ok && !sameConcreteType(source, target) {
		known.Count, known.Index, known.Reinterpreted = nil, nil, true
	}
	return known, ok
}

// movedRawPointerKnowledge moves a known address by count elements of the
// pointer's pointee. Storage of a whole variable or array stays the only
// storage a valid access can reach; other storage may have valid neighbours.
// Rules: rules/memory/raw_pointers.md — §§ 14(4), 14(10)-(12), 15.
func (a *Analyzer) movedRawPointerKnowledge(known rawPointerKnowledge, pointer Type, count ast.Expression) (rawPointerKnowledge, bool) {
	elements, constant := a.integerConstantValue(count)
	if constant && elements.Sign() == 0 {
		return known, true
	}
	if known.Address != nil {
		size, sized := a.rawPointeeSize(compilerKnownRawPointerElement(pointer))
		if constant && sized {
			known.Address = new(big.Int).Add(known.Address, new(big.Int).Mul(elements, size))
		} else {
			known.Address = nil
		}
	}
	known.Parameter = ""
	origin := known.Origin
	known.Origin = nil
	if origin != nil {
		moved := clonePlace(*origin)
		last := len(moved.Projections) - 1
		switch {
		case last < 0 && moved.RootKind != PlaceRootDeref && known.Count != nil, last < 0 && known.Reinterpreted && moved.RootKind != PlaceRootDeref && moved.RootKind != PlaceRootParameter:
			known.Origin = &moved
		case last >= 0 && moved.Projections[last].Kind == PlaceIndex && !known.Reinterpreted:
			step := &moved.Projections[last]
			if constant && !step.DynamicIndex && step.ConstantIndex != nil {
				step.ConstantIndex = new(big.Int).Add(step.ConstantIndex, elements)
			} else {
				step.DynamicIndex, step.ConstantIndex = true, nil
			}
			known.Origin = &moved
		}
	}
	if constant && known.Index != nil {
		known.Index = new(big.Int).Add(known.Index, elements)
	} else {
		known.Index = nil
	}
	return known, known.Origin != nil || known.Address != nil || known.Arena != nil || known.Ended != "" || known.Count != nil && known.Index != nil
}

// rawPointeeSize is the target size of one pointee, when the plan settles it.
// Rules: rules/memory/raw_pointers.md — §§ 14(4), 15(1), 15(5).
func (a *Analyzer) rawPointeeSize(pointee Type) (*big.Int, bool) {
	model := a.parameterCostModel()
	if model.resolver == nil {
		return nil, false
	}
	resolved := model.resolver.Resolve(a.LayoutRequirementOf(pointee))
	if !resolved.Complete() || resolved.SizeBytes == nil {
		return nil, false
	}
	return new(big.Int).Set(resolved.SizeBytes), true
}

// knownRawPointerOrigin is the Place a pointer expression certainly addresses.
// Rules: rules/memory/raw_pointers.md — §§ 17(7)-(9), 24(3).
func (a *Analyzer) knownRawPointerOrigin(pointer ast.Expression) (Place, bool) {
	known, ok := a.rawPointerKnowledgeOf(pointer)
	if !ok || known.Origin == nil || known.outsideStorage() {
		return Place{}, false
	}
	return clonePlace(*known.Origin), true
}

// outsideStorage reports an address before the first or after the last element
// of its storage. Such an address may exist, but nothing can be accessed there.
// Rules: rules/memory/raw_pointers.md — §§ 14(10), 15(3), 18(4)-(5).
func (known rawPointerKnowledge) outsideStorage() bool {
	return known.Count != nil && known.Index != nil && (known.Index.Sign() < 0 || known.Index.Cmp(known.Count) >= 0)
}

// recordRawReferenceOrigin publishes the storage a formed reference borrows, so
// its holder conflicts, escapes and ends like one created with ref. An unknown
// origin publishes nothing: the unsafe caller's contract bounds it.
// Rules: rules/memory/raw_pointers.md — § 18A(5)-(6);
// rules/memory/borrowing.md — § 5.2; rules/memory/lifetime_analysis.md — § 28.
func (a *Analyzer) recordRawReferenceOrigin(member *ast.MemberExpression, mutable bool, reference *Type) {
	delete(a.expressionReferenceOrigins, member)
	place, known := a.knownRawPointerOrigin(member.Object)
	if !known {
		return
	}
	root, found := a.symbols.lookup(place.Root)
	if !found {
		return
	}
	origin := localReferenceOrigin{Name: place.Root, Token: root.Token, Local: root.Local, Mutable: mutable}
	if holder, reference := a.localRefContainers[place.Root]; reference && root.Type.Kind == ReferenceType {
		if holder.Unknown {
			return
		}
		origin.Local = holder.Local
	}
	origin = localOriginWithPlaces(origin, placeOriginAlternatives(place))
	a.expressionReferenceOrigins[member] = origin
	reference.ReferenceOriginName, reference.ReferenceOriginToken = origin.Name, origin.Token
	reference.ReferenceOriginLocal, reference.ReferenceOriginStorage = origin.Local, root.Storage
	reference.ReferenceOriginGeneration = a.arenaGenerations[origin.Name]
}

// recordRawPointerKnowledgeBinding keeps what is known about the address a
// pointer binding is initialized with.
// Rules: rules/memory/raw_pointers.md — §§ 5.1, 24(3).
func (a *Analyzer) recordRawPointerKnowledgeBinding(name string, value ast.Expression) {
	symbol, ok := a.symbols.lookup(name)
	if !ok || !a.rawPointerBindingKeepsFacts(symbol) {
		return
	}
	if symbol.Type.Kind != RawPtrType {
		a.recordStoredRawPointers(name, symbol, value)
		return
	}
	if known, found := a.rawPointerKnowledgeOf(value); found {
		symbol.RawPointer = &known
		a.symbols.set(name, symbol)
	}
}

// rejectRawPointerOverflow rejects arithmetic on a constant address that
// leaves the target's address range.
// Rules: rules/memory/raw_pointers.md — §§ 15(1)-(2), 15(5).
func (a *Analyzer) rejectRawPointerOverflow(call *ast.CallExpression, member *ast.MemberExpression, pointer Type) bool {
	base, known := a.rawPointerKnowledgeOf(member.Object)
	if !known || base.Address == nil || a.targetUintWidthBits == 0 {
		return false
	}
	moved, _ := a.movedRawPointerKnowledge(base, pointer, call.Arguments[0])
	limit := new(big.Int).Lsh(big.NewInt(1), uint(a.targetUintWidthBits))
	if moved.Address == nil || moved.Address.Sign() >= 0 && moved.Address.Cmp(limit) < 0 {
		return false
	}
	a.reportInvalidRawPointerOperation(member.Property.Token, "Keep the computed address within the target's address range.",
		"RawPtr.%s moves the known address %s outside the target's %d-bit address range", member.Property.Value, base.Address, a.targetUintWidthBits)
	return true
}

// rejectKnownRawAddressConflict rejects typed access through an address known
// to lie outside its storage or in a dead Arena epoch.
// Rules: rules/memory/raw_pointers.md — §§ 11(4), 12(2), 18(4)-(5), 24(6)-(7), 34(2)-(4).
func (a *Analyzer) rejectKnownRawAddressConflict(member *ast.MemberExpression) bool {
	known, ok := a.rawPointerKnowledgeOf(member.Object)
	if !ok {
		return false
	}
	if known.outsideStorage() {
		a.reportRawPointerProvenInvalid(member.Property.Token, a.rawPointerCause(member.Object), diagnostics.RawPointerOutOfRange, "address computed here",
			"Keep the element offset within the storage the pointer was taken from. Adding unsafe cannot make storage exist outside it.",
			"RawPtr.%s through %s is outside its storage: element %s of %s", member.Property.Value, member.Object.String(), known.Index, known.Count)
		return true
	}
	if known.Ended != "" {
		a.reportRawPointerProvenInvalid(member.Property.Token, known.EndedFrom, diagnostics.RawPointerDanglingOrigin, "the address was returned here",
			"Return the value itself, or take the address of storage the caller owns. Unsafe cannot keep a function's local storage alive after it returns.",
			"RawPtr.%s through %s uses %s, which ended when its function returned", member.Property.Value, member.Object.String(), known.Ended)
		return true
	}
	if arena := known.Arena; arena != nil && !a.arenaGenerationCurrent(arena.Name, arena.Generation) {
		cause := a.rawPointerCause(member.Object)
		if ends := a.arenaInvalidations[arena.Name]; len(ends) != 0 {
			cause = ends[len(ends)-1].Source
		}
		a.reportRawPointerProvenInvalid(member.Property.Token, cause, diagnostics.RawPointerDanglingOrigin, "the Arena storage ended here",
			"Take a new pointer from storage allocated after the Arena was reset. A raw pointer does not keep its Arena epoch alive, and unsafe cannot restore it.",
			"RawPtr.%s through %s uses Arena storage that has ended", member.Property.Value, member.Object.String())
		return true
	}
	return false
}

// rawPointerCause is where the used address was chosen.
// Rules: rules/memory/raw_pointers.md — § 34(3).
func (a *Analyzer) rawPointerCause(pointer ast.Expression) lexer.Token {
	if binding, ok := pointer.(*ast.Identifier); ok {
		if symbol, found := a.symbols.lookup(binding.Value); found {
			return symbol.Token
		}
	}
	return expressionToken(pointer)
}

// rejectMisalignedRawAddress rejects typed access through, or a reference
// formed from, a constant address the pointee's alignment does not divide. An
// alignment the target does not settle remains the caller's obligation.
// Rules: rules/memory/raw_pointers.md — §§ 11(4), 12(2), 18(5), 34(2)-(4).
func (a *Analyzer) rejectMisalignedRawAddress(member *ast.MemberExpression, pointee Type) bool {
	known, ok := a.rawPointerKnowledgeOf(member.Object)
	if !ok || known.Address == nil {
		return false
	}
	address := known.Address
	required, settled := a.declaredAlignment(pointee, map[string]bool{})
	if !settled || required.Sign() <= 0 || new(big.Int).Mod(address, required).Sign() == 0 {
		return false
	}
	a.reportRawPointerProvenInvalid(member.Property.Token, a.rawPointerCause(member.Object), diagnostics.RawPointerMisaligned, "raw address chosen here",
		"Use an address that is a multiple of the pointee's alignment, or read the bytes through RawPtr[byte]. Adding unsafe cannot make a known misaligned address valid.",
		"RawPtr.%s needs %s-byte alignment for %s, but the address is known to be %s", member.Property.Value, required, typeDisplayName(pointee), address)
	return true
}
