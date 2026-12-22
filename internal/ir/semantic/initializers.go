package semantic

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// An `init` lowers to an ordinary function that returns the completed
// instance, or Result[T, E] when it names a construction error, and `new T(...)`
// is a direct call of it. While the body runs, every stored field of the
// instance is its own local storage: a field whose type has a default value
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
	return fb.buildCall(construction.Call)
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
	if len(target.Fields) != len(resolved) {
		return fb.unsupported("init of a type whose stored fields are not concrete", decl.Token)
	}
	build := &initializerBuild{target: target, typ: typ}
	loc := location(decl.Token)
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
		if built.cleanup && field.Defaulted {
			if err := fb.declareOwnedStorageAt(field.Name, decl.Token, field.Binding, field.Registration, value, concrete); err != nil {
				return err
			}
			built.owned = fb.ownedStorages[field.Binding]
			build.fields = append(build.fields, built)
			continue
		}
		id := fb.nextStorage
		fb.nextStorage++
		fb.fn.Storages = append(fb.fn.Storages, Storage{ID: id, Name: field.Name, Type: fieldType, Mutable: true, Class: StorageLocalAutomatic, AddressTaken: true, Staged: !field.Defaulted, Location: loc})
		built.owned = ownedStorage{storage: id, place: field.Place, typ: fieldType, scope: fb.currentCleanupScope()}
		fb.bindings[field.Binding] = binding{storage: id, typ: fieldType, mutable: true}
		if built.cleanup {
			if fb.ownedStorages == nil {
				fb.ownedStorages = map[sema.BindingID]ownedStorage{}
			}
			fb.ownedStorages[field.Binding] = built.owned
		}
		fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: loc})
		if field.Defaulted {
			fb.emit(Operation{Kind: OpStorageInit, Storage: id, Operands: []ValueID{value.id}, Location: loc})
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
	value := fb.result(op, fb.initializer.typ)
	if fb.resolved.ConstructionError == nil {
		return value, nil
	}
	return fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{value.id}, Location: loc}, fb.fn.ReturnType), nil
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
