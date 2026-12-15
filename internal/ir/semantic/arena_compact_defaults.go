package semantic

import (
	"fmt"
	"sec/internal/ast"
	"sec/internal/sema"
)

// buildCompactArenaDefault constructs canonical defaults without unrolling
// repetitions or copying a resource template. Each array element invokes an
// internal constructor; each invocation executes fresh Arena creation sites.
// Rules: rules/memory/arena.md §131(3)-(4),(15); default_values.md §65B(3).
func (fb *functionBuilder) buildCompactArenaDefault(typ sema.Type, value sema.DefaultResolution, plan sema.CompactArenaDefaultPlan, path string) (builtValue, error) {
	if value.Kind == sema.ArenaDefault {
		creation, ok := plan.Arenas[path]
		if !ok {
			return builtValue{}, fmt.Errorf("compact Arena default has no resolved creation at %s", path)
		}
		return fb.buildArenaDefault(&ast.StructLiteral{Token: plan.Source}, creation)
	}
	typeID, err := fb.owner.internType(typ)
	if err != nil {
		return builtValue{}, err
	}
	loc := location(plan.Source)
	if value.Kind == sema.ArrayDefault && sema.DefaultResolutionHasArena(value) && typ.Element != nil && value.ArrayElementDefault != nil {
		elementType, err := fb.owner.internType(*typ.Element)
		if err != nil {
			return builtValue{}, err
		}
		id := FunctionID(fmt.Sprintf("%s::$default-%d", fb.fn.ID, len(fb.owner.module.Functions)))
		fn := &Function{ID: id, Name: fmt.Sprintf("$default%d", len(fb.owner.module.Functions)), DefaultFactory: true, ReturnType: elementType, MayAllocate: string(sema.AllocationFree), Location: loc}
		block := &Block{ID: 0}
		fn.Blocks = []*Block{block}
		fb.owner.module.Functions = append(fb.owner.module.Functions, fn)
		factory := &functionBuilder{owner: fb.owner, fn: fn, current: block, nextStorage: 1, nextMatch: 1, nextLoop: 1}
		element, err := factory.buildCompactArenaDefault(*typ.Element, *value.ArrayElementDefault, plan, path+"/element")
		if err != nil {
			return builtValue{}, err
		}
		factory.markDefaultOrigin(element.id, DefaultContextArrayElement, value.ArrayElementDefault.Kind)
		factory.emit(Operation{Kind: OpReturn, Operands: []ValueID{element.id}, Location: loc})
		result := fb.newValue(typeID, OwnershipOwned, loc)
		fb.emit(Operation{Kind: OpArrayDefaultEach, Callee: id, Results: []Value{result}, ArrayElementType: elementType, ArrayLength: value.ArrayLengthDecimal, Location: loc})
		return builtValue{id: result.ID, typ: typeID}, nil
	}
	if value.Kind == sema.UnionDefault && sema.DefaultResolutionHasArena(value) {
		definition, ok := fb.owner.unionDefinition(typeID)
		if !ok {
			return builtValue{}, fmt.Errorf("compact union default has no definition")
		}
		var variant sema.UnionVariant
		var index int
		found := false
		for i, candidate := range typ.UnionVariants {
			if candidate.Name == value.Variant {
				variant, index, found = candidate, i, true
				break
			}
		}
		if !found {
			return builtValue{}, fmt.Errorf("compact union default has no selected variant")
		}
		op := Operation{Kind: OpUnionConstruct, UnionVariant: UnionVariantIndex(index), Location: loc}
		add := func(v builtValue) {
			op.Operands = append(op.Operands, v.id)
			action := UnionPayloadConstructDirect
			if ownedCopyClass(fb.owner.module, v.typ) == "trivial" && trivialDestruction(fb.owner.module, v.typ) {
				action = UnionPayloadCopyTrivial
			}
			op.PayloadActions = append(op.PayloadActions, action)
		}
		if value.Payload != nil && variant.Payload != nil {
			child, err := fb.buildCompactArenaDefault(*variant.Payload, *value.Payload, plan, path+"/payload")
			if err != nil {
				return builtValue{}, err
			}
			add(child)
		}
		for i, field := range value.Fields {
			child, err := fb.buildCompactArenaDefault(variant.PayloadFields[i].Type, field.Value, plan, fmt.Sprintf("%s/field%d", path, i))
			if err != nil {
				return builtValue{}, err
			}
			add(child)
			op.UnionFields = append(op.UnionFields, definition.Variants[index].PayloadFields[i].Name)
		}
		return fb.result(op, typeID), nil
	}
	if value.Kind == sema.StructDefault && sema.DefaultResolutionHasArena(value) {
		op := Operation{Kind: OpStructConstruct, Location: loc}
		for i, field := range value.Fields {
			var fieldType sema.Type
			for _, declared := range typ.Fields {
				if declared.Name == field.Name {
					fieldType = declared.Type
					break
				}
			}
			fieldValue, err := fb.buildCompactArenaDefault(fieldType, field.Value, plan, fmt.Sprintf("%s/field%d", path, i))
			if err != nil {
				return builtValue{}, err
			}
			fb.markDefaultOrigin(fieldValue.id, DefaultContextAggregate, field.Value.Kind)
			op.Operands = append(op.Operands, fieldValue.id)
			op.StructOrigins = append(op.StructOrigins, StructOriginDefault)
			op.StructActions = append(op.StructActions, StructActionConstructDirect)
		}
		return fb.result(op, typeID), nil
	}
	return fb.buildResolvedDefault(typ, value, loc)
}

// verifyArrayDefaultEach admits only a zero-argument, infallible internal
// canonical default constructor, never an arbitrary user callable. The body
// whitelist excludes allocation, context lookup, callbacks and partial failure.
// Rules: rules/types/default_values.md §§37,49,65B(3); P19 §§68,166.
func verifyArrayDefaultEach(module *Module, op Operation, functions map[FunctionID]*Function) error {
	if len(op.Results) != 1 || len(op.Operands) != 0 || op.Results[0].Ownership != OwnershipOwned {
		return fmt.Errorf("array.default-each requires one owned result and no template")
	}
	typ, ok := module.Types.Lookup(op.Results[0].Type)
	for ok && typ.Kind == TypeNamed {
		typ, ok = module.Types.Lookup(typ.Base)
	}
	length, valid := parseCanonicalArrayLength(op.ArrayLength)
	if !ok || typ.Kind != TypeArray || typ.Element != op.ArrayElementType || typ.Length != op.ArrayLength || !valid || length.Sign() <= 0 || !typeContainsArena(module, typ.Element) {
		return fmt.Errorf("array.default-each requires a nonempty Arena-bearing fixed array")
	}
	return verifyDefaultFactory(module, functions[op.Callee], typ.Element, functions, map[FunctionID]bool{})
}

// verifyDefaultFactory checks the entire acyclic constructor graph, including
// nested repeats; an internal marker alone never certifies a user callback.
// Rules: rules/types/default_values.md §§37,49,65B(3); P19 §166.
func verifyDefaultFactory(module *Module, factory *Function, element TypeID, functions map[FunctionID]*Function, active map[FunctionID]bool) error {
	if factory == nil || !factory.DefaultFactory || factory.Extern || factory.Imported || factory.Unsafe || factory.ABI != "" || factory.LinkName != "" || factory.RequiresAllocationContext || len(factory.Parameters) != 0 || factory.ReturnType != element || factory.MayAllocate != string(sema.AllocationFree) || len(factory.Blocks) != 1 || active[factory.ID] {
		return fmt.Errorf("array.default-each requires an acyclic internal canonical element default factory")
	}
	active[factory.ID] = true
	defer delete(active, factory.ID)
	for _, step := range factory.Blocks[0].Operations {
		switch step.Kind {
		case OpArrayDefaultEach:
			if err := verifyDefaultFactory(module, functions[step.Callee], step.ArrayElementType, functions, active); err != nil {
				return err
			}
		case OpConstInt, OpConstBool, OpConstFloat, OpConstDecimal, OpConstString, OpEnumConstant, OpStructConstruct, OpUnionConstruct, OpArrayDefault, OpArrayFill, OpDynamicArrayEmpty, OpArenaCreateDefault, OpReturn:
		default:
			return fmt.Errorf("default factory contains non-default operation %s", step.Kind)
		}
	}
	return nil
}
