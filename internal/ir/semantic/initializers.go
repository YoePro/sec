package semantic

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// An `init` lowers to an ordinary function that returns the completed
// instance, or Result[T, E] when it names a construction error, and `new T(...)`
// is a direct call of it. The instance is one local storage, and while the body
// runs every stored field of it is a value of its own: a field whose type has a default value
// holds it from entry and any other field is written before it is read, which
// Sema has proven. An owned field registers its own cleanup when it is set, so a
// failure destroys exactly the fields that were set, latest first, and the
// type's custom free runs only for a completed instance.
//
// Rules:
//   - rules/declarations/impl.md — §§ 15, 16, 18
//   - rules/memory/destruction.md — § 14
//   - rules/compiler/semantic_ir.md — § 60 "Function representation"

// initializerField is one field of the instance under construction.
type initializerField struct {
	sema     sema.ResolvedInitializerField
	concrete sema.Type
	typ      TypeID
	owned    ownedStorage
	// cleanup reports a field whose value needs destruction here.
	cleanup bool
}

// initializerBuild is the state of the init body being built.
type initializerBuild struct {
	target sema.Type
	typ    TypeID
	fields []initializerField
	// storage holds the instance.
	storage StorageID
	// register marks a detached register, which is read and written whole.
	register bool
}

// initializerDeclaration presents an init as a function declaration for the
// shared function builder.
// Rules: rules/declarations/impl.md — §§ 15.1, 18.
func initializerDeclaration(initializer *ast.InitDeclaration) *ast.FunctionDeclaration {
	return &ast.FunctionDeclaration{Token: initializer.Token, Name: &ast.Identifier{Token: initializer.Token, Value: "init"},
		Attributes: initializer.Attributes, Parameters: initializer.Parameters, Body: initializer.Body}
}

// initializerFunction is an init as the function its callers see: it returns
// the instance it builds.
// Rules: rules/declarations/impl.md — §§ 15.1, 15.2.
func initializerFunction(function sema.Function, target sema.Type) sema.Function {
	function.Name = "init"
	function.ReturnType = target
	if function.ConstructionError != nil {
		function.ReturnType = sema.Type{Name: "Result", Kind: sema.ResultType, TypeArgs: []sema.Type{target, *function.ConstructionError}}
	}
	return function
}

// registerInitializer registers an init body; the `new` that selects it
// demands it, like a property accessor.
// Rules: rules/declarations/impl.md — § 16; rules/compiler/monomorphization.md — § 9.3.
func (b *builder) registerInitializer(owner string, initializer *ast.InitDeclaration, imported bool) {
	if initializer == nil || initializer.Body == nil {
		return
	}
	declared, ok := b.analyzer.ResolvedInitializerDeclaration(owner, initializer)
	if !ok || declared.ConstructionType == nil {
		return
	}
	function := initializerFunction(declared, *declared.ConstructionType)
	key := genericTemplateKey(function)
	concrete := len(b.analyzer.GenericTypeParameters(owner)) == 0
	if imported && concrete {
		b.importedAccessors[key] = initializerDeclaration(initializer)
		return
	}
	b.registerGenericTemplate(initializerDeclaration(initializer), function)
	if concrete {
		if b.specializations.accessors == nil {
			b.specializations.accessors = map[string]sema.Function{}
		}
		b.specializations.accessors[key] = function
	}
}

// buildNew lowers `new T(...)`: a call of the selected init, or the default
// value of a type constructed without one.
// Rules: rules/declarations/impl.md — §§ 15.6, 16.
func (fb *functionBuilder) buildNew(expr *ast.NewExpression) (builtValue, error) {
	construction, ok := fb.owner.analyzer.ResolvedConstructionOf(expr)
	if !ok {
		return builtValue{}, fb.unsupported("unresolved construction", expr.Token)
	}
	if construction.Implicit {
		target := fb.owner.concreteType(construction.Target)
		return fb.buildResolvedDefault(target, sema.DefaultValueOf(target), location(expr.Token))
	}
	if construction.Call == nil {
		return builtValue{}, fb.unsupported("construction without a resolved init call", expr.Token)
	}
	value, err := fb.buildCall(construction.Call)
	if err != nil {
		return builtValue{}, err
	}
	if plan, constrained := fb.owner.analyzer.ResolvedConstrainedConstructionOf(expr); constrained && len(plan.Predicates) != 0 && construction.ErrorType != nil {
		// The init yields a Result; its try checks the Ok value.
		if _, protected := fb.contractFailurePoint(expr); !protected {
			return builtValue{}, fb.unsupported("fallible init of the constrained type "+construction.Target.Name+" outside try", expr.Token)
		}
		return value, nil
	}
	return fb.checkConstruction(expr, value)
}

// demandInitializer returns the function a `new` calls and its signature.
// Rules: rules/declarations/impl.md — § 16; rules/compiler/monomorphization.md — § 9.3.
func (fb *functionBuilder) demandInitializer(selected sema.Function, token lexer.Token) (FunctionID, sema.Function, error) {
	if selected.ConstructionType == nil {
		return "", selected, fb.unsupported("init without a construction type", token)
	}
	target := fb.owner.concreteType(*selected.ConstructionType)
	return fb.demandAccessor(initializerFunction(selected, target), target, token)
}

// enterInitializer declares the fields of the instance an init builds.
// Rules: rules/declarations/impl.md — § 18; rules/memory/destruction.md — §§ 14.1–14.3.
func (fb *functionBuilder) enterInitializer(decl *ast.FunctionDeclaration) error {
	resolved, ok := fb.owner.analyzer.ResolvedInitializerFieldsOf(*fb.resolved)
	if !ok || fb.resolved.ConstructionType == nil {
		return fb.unsupported("init of a type without resolved stored fields", decl.Token)
	}
	target := fb.owner.concreteType(fb.resolved.ReturnType)
	if fb.resolved.ConstructionError != nil {
		target = target.TypeArgs[0]
	}
	typ, err := fb.owner.internType(target)
	if err != nil {
		return locateUnsupportedType(err, decl.Token)
	}
	if target.Kind == sema.RegisterType {
		return fb.enterRegisterInitializer(target, typ, resolved, location(decl.Token))
	}
	if len(target.Fields) != len(resolved) {
		return fb.unsupported("init of a type whose stored fields are not concrete", decl.Token)
	}
	loc := location(decl.Token)
	build := &initializerBuild{target: target, typ: typ, storage: fb.nextStorage}
	fb.nextStorage++
	fb.fn.Storages = append(fb.fn.Storages, Storage{ID: build.storage, Name: "self", Type: typ, Mutable: true, Class: StorageLocalAutomatic, AddressTaken: true, Staged: true, Location: loc})
	fb.emit(Operation{Kind: OpStorageDeclare, Storage: build.storage, Location: loc})
	for index, field := range resolved {
		concrete := target.Fields[index].Type
		fieldType, err := fb.owner.internType(concrete)
		if err != nil {
			return locateUnsupportedType(err, decl.Token)
		}
		built := initializerField{sema: field, concrete: concrete, typ: fieldType, cleanup: !fb.owner.concreteTriviallyDestructible(concrete)}
		if built.cleanup && (!field.Owned || !fb.owner.lowersOwnership()) {
			return fb.unsupported("init of an owned field without resolved cleanup", decl.Token)
		}
		if built.cleanup {
			if fb.pathDependent == nil {
				fb.pathDependent = map[sema.BindingID]bool{}
			}
			fb.pathDependent[field.Binding] = true
		}
		var value builtValue
		if field.Defaulted {
			if value, err = fb.buildResolvedDefault(concrete, sema.DefaultValueOf(concrete), loc); err != nil {
				return err
			}
			fb.markDefaultOrigin(value.id, DefaultContextOmittedField, sema.DefaultValueOf(concrete).Kind)
		}
		built.owned = ownedStorage{storage: build.storage, place: field.Place, typ: fieldType, scope: fb.currentCleanupScope(), instance: typ, field: StructFieldID(index)}
		if built.cleanup {
			if fb.ownedStorages == nil {
				fb.ownedStorages = map[sema.BindingID]ownedStorage{}
			}
			fb.ownedStorages[field.Binding] = built.owned
		}
		if field.Defaulted {
			place := fb.ownedStoragePlace(built.owned, decl.Token)
			facts := &OwnershipFacts{}
			if built.cleanup {
				facts.NewCleanup = uint32(field.Registration.Action)
			}
			fb.emit(Operation{Kind: OpOwnInitializePlace, Operands: []ValueID{place.id, value.id}, Ownership: facts, Location: loc})
			if built.cleanup {
				if err := fb.trackOwned(decl.Token, field.Registration, place, concrete); err != nil {
					return err
				}
			}
		}
		build.fields = append(build.fields, built)
	}
	fb.initializer = build
	return nil
}

// initializerPlace projects a stored-field path of the instance under
// construction from the storage of its first field.
// Rules: rules/declarations/impl.md — § 18.
func (fb *functionBuilder) initializerPlace(plans []sema.ResolvedStructMemberPlan, steps []ast.Expression) (builtValue, bool, error) {
	if len(plans) == 0 || int(plans[0].FieldID) >= len(fb.initializer.fields) {
		return builtValue{}, false, fb.unsupported("self as a whole inside init", expressionToken(steps[0]))
	}
	field := fb.initializer.fields[plans[0].FieldID]
	place := fb.ownedStoragePlace(field.owned, expressionToken(steps[0]))
	for index, plan := range plans[1:] {
		fieldType, err := fb.owner.internType(plan.MemberType)
		if err != nil {
			return builtValue{}, false, err
		}
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fieldType, Mutable: true})
		place = fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{place.id}, StructField: StructFieldID(plan.FieldID), Place: placeMetadataOf(field.owned.place), Location: locationFromExpression(steps[index+1])}, placeType)
	}
	return place, true, nil
}

// initializerSelf is the whole instance an init builds. Sema has proven that
// every field is set where self is used as a whole.
// Rules: rules/declarations/impl.md — § 15.5.
func (fb *functionBuilder) initializerSelf(loc Location) (builtValue, error) {
	if len(fb.initializer.fields) == 0 {
		return builtValue{}, &UnsupportedFeatureError{Feature: "self of a type without stored fields inside init", Package: fb.owner.maxPackage, Location: loc}
	}
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fb.initializer.typ, Mutable: true})
	return fb.placeResult(Operation{Kind: OpPlaceStorageRoot, Storage: fb.initializer.storage, Place: placeMetadataOf(fb.initializer.fields[0].owned.place), Location: loc}, placeType), nil
}

// borrowInitializerSelf borrows the instance an init builds for the duration
// of one instance-method call.
// Rules: rules/declarations/impl.md — § 15.5; rules/memory/borrowing.md — § 11.3.
func (fb *functionBuilder) borrowInitializerSelf(mutable bool, loc Location) (builtValue, error) {
	place, err := fb.initializerSelf(loc)
	if err != nil {
		return builtValue{}, err
	}
	origin := fb.initializer.fields[0].owned.place
	fb.callBorrows++
	borrow := firstCallBorrow + fb.callBorrows
	metadata := &ReferenceMetadata{Borrow: borrow, Lifetime: borrow, Validity: ReferenceProven, ProofProvenance: "lexical-borrow",
		AddressSpace: AddressSpaceOrdinary, AddressStability: string(sema.AddressStabilityStable), Provenance: string(sema.ReferenceProvenanceLocal),
		OriginStorages: []uint32{uint32(origin.RootID)}}
	kind, ownership := OpReferenceBorrowShared, OwnershipSharedReference
	if mutable {
		kind, ownership = OpReferenceBorrowMutable, OwnershipMutableReference
	}
	referenceType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: fb.initializer.typ, Mutable: mutable})
	value := fb.newValue(referenceType, ownership, loc)
	fb.emit(Operation{Kind: kind, Operands: []ValueID{place.id}, Results: []Value{value}, Reference: metadata, Location: loc})
	fb.recordReference(value.ID, metadata)
	return builtValue{id: value.ID, typ: referenceType}, nil
}

// borrowInitializerPlace borrows self or a stored field of it inside an init.
// The init owns the instance in its own storage, so the borrow is a new one and
// no reborrow of a caller's reference.
// Rules: rules/declarations/impl.md — §§ 15.5, 18; rules/memory/borrowing.md — § 11.
func (fb *functionBuilder) borrowInitializerPlace(reference *ast.RefExpression, plan sema.ResolvedReferencePlan, place builtValue) (builtValue, error) {
	if plan.Facts.Provenance == sema.ReferenceProvenanceReceiver {
		plan.Facts.Provenance, plan.Facts.ProofProvenance = sema.ReferenceProvenanceLocal, "lexical-borrow"
	}
	return fb.emitBorrow(reference, plan, place)
}

// moveReceiverField moves an owned stored field out of the receiver. Sema has
// proven that the field is set again before self is used as a whole or the
// body ends. A field an init moves out ends its own registration.
// Rules: rules/declarations/impl.md — §§ 15.5, 18; rules/memory/destruction.md — § 14.3.
func (fb *functionBuilder) moveReceiverField(member ast.Expression) (builtValue, bool, error) {
	plans, steps, rooted, ok := fb.receiverFieldPath(member)
	if !rooted {
		return builtValue{}, false, nil
	}
	token := expressionToken(member)
	if !ok {
		return builtValue{}, true, fb.unsupported("P17 field move through an unresolved field", token)
	}
	place, mutable, err := fb.receiverPlace(plans, steps)
	if err != nil {
		return builtValue{}, true, err
	}
	if !mutable {
		return builtValue{}, true, fb.unsupported("P17 field move out of a shared receiver", token)
	}
	element, _ := fb.owner.module.Types.Lookup(place.typ)
	move := Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{place.id}, Ownership: &OwnershipFacts{}, Location: location(token)}
	if fb.initializer == nil || len(plans) > 1 {
		return fb.result(move, element.Element), true, nil
	}
	field := fb.initializer.fields[plans[0].FieldID]
	action, tracked := fb.trackedActions[field.sema.Binding]
	if !tracked {
		return builtValue{}, true, fb.unsupported("P17 move of an init field that was never set", token)
	}
	cancels := fb.ownedCancels(field.sema.Binding, action, "moved", true, location(token))
	if plan, _ := fb.owner.analyzer.ResolvedTransferPlanOf(member); plan.Site == sema.TransferSiteArgument {
		// Moved out only when the call commits (destruction.md § 9.2(3)).
		moved := fb.deferredResult(move, element.Element)
		fb.pendingArgumentCancels = append(fb.pendingArgumentCancels, cancels...)
		return moved, true, nil
	}
	moved := fb.result(move, element.Element)
	fb.emitAll(cancels)
	return moved, true, nil
}

// assignInitializerField sets a whole owned field: a value it already holds is
// destroyed, and a field set for the first time registers its cleanup.
// Rules: rules/memory/destruction.md — §§ 13, 14.2, 14.3.
func (fb *functionBuilder) assignInitializerField(stmt *ast.AssignmentStatement, field initializerField) error {
	assignment, ok := fb.owner.analyzer.ResolvedOwnedCleanupAssignmentOf(stmt)
	if !ok {
		return fb.unsupported("init field assignment without resolved field state", stmt.Token)
	}
	return fb.assignOwnedStorage(stmt, field.sema.Binding, field.owned, assignment, field.concrete)
}

// completeInitializer builds the value a successful init returns: the
// instance of its fields, each moved out of its own storage.
// Rules: rules/declarations/impl.md — § 15.5; rules/memory/destruction.md — § 14.1.
func (fb *functionBuilder) completeInitializer(token lexer.Token) (builtValue, error) {
	loc := location(token)
	if fb.initializer.register {
		place, err := fb.initializerSelf(loc)
		if err != nil {
			return builtValue{}, err
		}
		return fb.initializerResult(fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, fb.initializer.typ), loc), nil
	}
	op := Operation{Kind: OpStructConstruct, Location: loc}
	for _, field := range fb.initializer.fields {
		place := fb.ownedStoragePlace(field.owned, token)
		action := StructActionConstructDirect
		var value builtValue
		switch {
		case field.cleanup:
			action, tracked := fb.trackedActions[field.sema.Binding]
			if !tracked {
				return builtValue{}, fb.unsupported("init completing with an owned field that was never set", token)
			}
			value = fb.result(Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{place.id}, Ownership: &OwnershipFacts{}, Location: loc}, field.typ)
			fb.emitAll(fb.ownedCancels(field.sema.Binding, action, "transferred", true, loc))
		case isBorrowValueType(fb.owner.module, field.typ):
			// The instance takes over the reference its field was given.
			value = fb.result(Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{place.id}, Ownership: &OwnershipFacts{}, Location: loc}, field.typ)
		case fb.owner.concreteTriviallyCopyable(field.concrete):
			action = StructActionCopyTrivial
			value = fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, field.typ)
		default:
			return builtValue{}, fb.unsupported("init field that is neither trivially copyable nor owned", token)
		}
		op.Operands = append(op.Operands, value.id)
		op.StructOrigins = append(op.StructOrigins, StructOriginExplicit)
		op.StructActions = append(op.StructActions, action)
	}
	return fb.initializerResult(fb.result(op, fb.initializer.typ), loc), nil
}

// initializerResult is what the function implementing an init returns for a
// completed instance: the instance, or Ok of it for a fallible init.
// Rules: rules/declarations/impl.md — §§ 15.1, 15.2.
func (fb *functionBuilder) initializerResult(value builtValue, loc Location) builtValue {
	if fb.resolved.ConstructionError == nil {
		return value
	}
	return fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{value.id}, Location: loc}, fb.fn.ReturnType)
}

// enterRegisterInitializer starts the register an init builds: every bit zero,
// then the default of each field whose default is not zero. Sema has proven
// that a field without a default is set before it is used.
// Rules: rules/declarations/impl.md — §§ 15.5, 18;
// rules/declarations/registers.md — §§ 5, 12.3; rules/types/default_values.md — § 2.
func (fb *functionBuilder) enterRegisterInitializer(target sema.Type, typ TypeID, resolved []sema.ResolvedInitializerField, loc Location) error {
	if len(resolved) == 0 {
		return &UnsupportedFeatureError{Feature: "init of a register without fields", Package: fb.owner.maxPackage, Location: loc}
	}
	build := &initializerBuild{target: target, typ: typ, storage: fb.nextStorage, register: true}
	fb.nextStorage++
	fb.fn.Storages = append(fb.fn.Storages, Storage{ID: build.storage, Name: "self", Type: typ, Mutable: true, Class: StorageLocalAutomatic, AddressTaken: true, Location: loc})
	fb.emit(Operation{Kind: OpStorageDeclare, Storage: build.storage, Location: loc})
	zero := fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int), Location: loc}, unsignedCarrier(fb.owner.module.Types, 8))
	value := fb.result(Operation{Kind: OpRegisterValueFromBits, Operands: []ValueID{zero.id},
		RegisterConversion: &RegisterConversionFacts{Register: typ, Basis: string(sema.RegisterFitConstant)}, Location: loc}, typ)
	for index, field := range resolved {
		fieldType, err := fb.owner.internType(field.Type)
		if err != nil {
			return err
		}
		build.fields = append(build.fields, initializerField{sema: field, concrete: field.Type, typ: fieldType,
			owned: ownedStorage{storage: build.storage, place: field.Place, typ: fieldType, scope: fb.currentCleanupScope(), instance: typ, field: StructFieldID(index)}})
		if !field.Defaulted || field.Type.Kind != sema.EnumType {
			// Every other defaultable field type starts at zero.
			continue
		}
		initial, err := fb.buildResolvedDefault(field.Type, sema.DefaultValueOf(field.Type), loc)
		if err != nil {
			return err
		}
		value = fb.result(Operation{Kind: OpRegisterValueUpdate, Operands: []ValueID{value.id, initial.id}, RegisterField: RegisterFieldID(field.Index),
			RegisterWrite: RegisterWriteProof{Basis: string(sema.RegisterWriteTyped)}, Location: loc}, typ)
	}
	fb.emit(Operation{Kind: OpStorageInit, Storage: build.storage, Operands: []ValueID{value.id}, Location: loc})
	fb.initializer = build
	return nil
}

// enclosingResult is the Result a propagated failure leaves the function
// with. Sema sees an init as completing without a value; the function that
// implements it returns the instance.
// Rules: rules/declarations/impl.md — §§ 15.1, 15.2.
func (fb *functionBuilder) enclosingResult(enclosing sema.Type) (TypeID, error) {
	if fb.initializer != nil && enclosing.Kind == sema.ResultType && len(enclosing.TypeArgs) == 2 && enclosing.TypeArgs[0].Kind == sema.VoidType {
		return fb.fn.ReturnType, nil
	}
	return fb.owner.internType(enclosing)
}
