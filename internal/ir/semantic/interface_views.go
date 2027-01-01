package semantic

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/abi"
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// Borrowed interface views. A view is a reference whose referent type is the
// interface itself, together with the dispatch table of the conformance it was
// made from. The tables are immutable module facts, one for each pair of a
// concrete type and a complete interface instance; every view of the pair
// names the same one. A call through a view is an ordinary direct call of the
// slot's declaration, so its arguments, borrows, ownership and call ABI follow
// the same rules as any other call; that declaration has no body, and lowering
// reaches the implementation through the table.
//
// Rules:
//   - rules/declarations/interfaces.md — § 7.2
//   - rules/compiler/semantic_ir.md — § 63(6)–(7), § 64(8)

// TypeInterface is the referent of a borrowed interface view. No value has it.
// Rules: rules/declarations/interfaces.md — § 7.2(1).
const TypeInterface TypeKind = "interface"

const (
	// OpInterfaceView makes a view of a reference to a concrete object.
	OpInterfaceView OpKind = "interface.view"
	// OpInterfaceUpcast turns a view into one of an inherited interface.
	OpInterfaceUpcast OpKind = "interface.upcast"
)

// The identities of the compiler-made functions of dispatch: the declaration
// of a slot and the adapter around an implementing method.
const (
	interfaceSlotPrefix    = "interface-slot:"
	interfaceAdapterPrefix = "interface-adapter:"
)

// InterfaceTableID identifies one dispatch table of a module, from one.
type InterfaceTableID uint32

// InterfaceDefinition is the dispatch shape of one interface instance: the
// declaration every call of a slot names, and the direct parents, in order.
// Rules: rules/declarations/interfaces.md — § 7.2(3)–(4), (7).
type InterfaceDefinition struct {
	TypeID  TypeID
	Slots   []InterfaceSlotDefinition
	Parents []TypeID `json:",omitempty"`
}

// InterfaceSlotDefinition is one slot: the requirement's kind and name, and
// the body-less function that states the contract it is called through.
// Rules: rules/declarations/interfaces.md — § 7.2(3), (6).
type InterfaceSlotDefinition struct {
	Kind   sema.InterfaceSlotKind
	Name   string
	Callee FunctionID
}

// InterfaceTable is the dispatch table of one conformance: the implementing
// function of every slot, and the tables of the same concrete type for the
// interface's direct parents.
// Rules: rules/declarations/interfaces.md — § 7.2(2), (5)–(8).
type InterfaceTable struct {
	ID        InterfaceTableID
	Concrete  TypeID
	Interface TypeID
	Slots     []FunctionID
	Parents   []InterfaceTableID `json:",omitempty"`
}

// InterfaceSlotFacts mark the declaration of a slot. Guarantees is the
// contract the requirement declares, in canonical order; what an implementation
// is proven to do beyond it is no fact of the slot.
// Rules: rules/declarations/interfaces.md — § 7 Amendment MD-053, § 7.2(6).
type InterfaceSlotFacts struct {
	Interface  TypeID
	Slot       int
	Guarantees []sema.Guarantee `json:",omitempty"`
}

// internInterfaceType interns the referent type of a view.
// Rules: rules/declarations/interfaces.md — § 7.2(1)–(2).
func (b *builder) internInterfaceType(t sema.Type) TypeID {
	module, identity := b.semanticIdentity(t)
	return b.module.Types.Intern(Type{Kind: TypeInterface, Name: t.Name, Module: module, Identity: identity})
}

// interfaceDefinition is the dispatch shape of a concrete interface instance,
// declared in the module at its first use.
// Rules: rules/declarations/interfaces.md — § 7.2(3)–(6).
func (b *builder) interfaceDefinition(iface sema.Type, site lexer.Token) (*InterfaceDefinition, sema.InterfaceDispatch, error) {
	dispatch, ok := b.analyzer.InterfaceDispatchOf(b.concreteType(iface))
	if !ok {
		return nil, dispatch, &UnsupportedFeatureError{Feature: "interface " + iface.Name + " without a resolved dispatch shape", Package: b.maxPackage, Location: location(site)}
	}
	id, err := b.internType(dispatch.Interface)
	if err != nil {
		return nil, dispatch, locateUnsupportedType(err, site)
	}
	for _, definition := range b.module.Interfaces {
		if definition.TypeID == id {
			return definition, dispatch, nil
		}
	}
	definition := &InterfaceDefinition{TypeID: id}
	b.module.Interfaces = append(b.module.Interfaces, definition)
	for _, parent := range dispatch.Parents {
		inherited, _, err := b.interfaceDefinition(parent, site)
		if err != nil {
			return nil, dispatch, err
		}
		definition.Parents = append(definition.Parents, inherited.TypeID)
	}
	if last := len(dispatch.Slots) - 1; dispatch.Slots[last].Implicit && b.maxPackage < arenaLoweringPackage {
		// The text may be materialized, which needs an allocation context.
		dispatch.Slots = dispatch.Slots[:last]
	}
	for index, slot := range dispatch.Slots {
		callee, err := b.interfaceSlotCallee(id, dispatch.Interface, index, slot, site)
		if err != nil {
			return nil, dispatch, err
		}
		definition.Slots = append(definition.Slots, InterfaceSlotDefinition{Kind: slot.Kind, Name: slot.Name, Callee: callee})
	}
	return definition, dispatch, nil
}

// interfaceSlotCallee declares the contract of one slot: the view as receiver,
// then the requirement's parameters and result. A caller may rely only on the
// guarantees the requirement declares.
// Rules: rules/declarations/interfaces.md — §§ 3.1, 7.2(3), (6).
func (b *builder) interfaceSlotCallee(iface TypeID, source sema.Type, index int, slot sema.InterfaceSlot, site lexer.Token) (FunctionID, error) {
	typ, _ := b.module.Types.Lookup(iface)
	suffix := map[sema.InterfaceSlotKind]string{sema.InterfaceSlotGetter: ".get", sema.InterfaceSlotSetter: ".set"}[slot.Kind]
	if slot.Kind == sema.InterfaceSlotSetter && slot.Requirement.ReturnType.Kind == sema.ResultType {
		suffix = ".try-set"
	}
	id := FunctionID(fmt.Sprintf(interfaceSlotPrefix+"%s#%d", typ.Identity, index))
	returned, err := b.internSignatureType(slot.Requirement.ReturnType)
	if err != nil {
		return "", locateUnsupportedType(err, site)
	}
	at := location(slot.Requirement.Token)
	fn := &Function{ID: id, Name: source.Name + "." + slot.Name + suffix, ReturnType: returned, MayAllocate: string(sema.AllocationUnknown),
		InterfaceSlot: &InterfaceSlotFacts{Interface: iface, Slot: index}, Location: at}
	for _, guarantee := range slot.Requirement.EffectGuarantees {
		fn.InterfaceSlot.Guarantees = append(fn.InterfaceSlot.Guarantees, guarantee.Guarantee)
		switch guarantee.Guarantee {
		case sema.GuaranteeNoAlloc:
			fn.NoAlloc, fn.MayAllocate = true, string(sema.AllocationFree)
		case sema.GuaranteeNoPanic:
			fn.NoPanic, fn.NoPanicSource = true, "interface requirement"
		}
	}
	if !fn.NoAlloc && b.maxPackage >= arenaLoweringPackage {
		// An implementation the requirement lets allocate uses the caller's
		// allocation context, so the slot carries it (package19 §§ 56-58).
		fn.RequiresAllocationContext = true
		fn.Parameters = append(fn.Parameters, Parameter{Name: "$context", HiddenAllocationContext: true, Location: at,
			Value: Value{ID: 1, Type: b.module.Types.InternAllocationContext(), Ownership: OwnershipCompilerTemporary, Location: at}})
	}
	add := func(name string, typ TypeID, ownership OwnershipClass, reference bool) {
		value := Value{ID: ValueID(len(fn.Parameters) + 1), Type: typ, Ownership: ownership, Location: at}
		parameter := Parameter{Name: name, Value: value, Location: at}
		if reference {
			parameter.Reference = packReference(packIdentity+uint32(value.ID), sema.ReferenceProvenanceParameter, "caller-owned-borrow")
		}
		fn.Parameters = append(fn.Parameters, parameter)
	}
	receiver := OwnershipSharedReference
	if slot.Requirement.ReceiverMutable {
		receiver = OwnershipMutableReference
	}
	add("self", b.module.Types.Intern(Type{Kind: TypeReference, Element: iface, Mutable: slot.Requirement.ReceiverMutable}), receiver, true)
	for _, parameter := range slot.Requirement.Parameters {
		id, ownership, err := b.parameterType(parameter)
		if err != nil {
			return "", locateUnsupportedType(err, site)
		}
		add(parameter.Name, id, ownership, ownership == OwnershipSharedReference || ownership == OwnershipMutableReference)
		fn.Parameters[len(fn.Parameters)-1].Consuming = parameter.Consuming
	}
	if typeHasKind(b.module.Types, returned, TypeReference, TypeSharedSlice, TypeMutableSlice, TypeStringView) {
		// The requirement does not say which argument the result refers to,
		// so it may be the object itself.
		fn.ReturnOrigins = []ReturnOrigin{{Kind: ReturnOriginParameter, Parameter: hiddenParameterCount(fn)}}
	}
	b.module.Functions = append(b.module.Functions, fn)
	return id, nil
}

// interfaceTable is the dispatch table of concrete's conformance to iface,
// made at its first use together with the tables of the parents it names.
// Rules: rules/declarations/interfaces.md — § 7.2(2), (5)–(7).
func (fb *functionBuilder) interfaceTable(concrete, iface sema.Type, site lexer.Token) (InterfaceTableID, error) {
	b := fb.owner
	definition, dispatch, err := b.interfaceDefinition(iface, site)
	if err != nil {
		return 0, err
	}
	object, err := b.internType(concrete)
	if err != nil {
		return 0, locateUnsupportedType(err, site)
	}
	for _, table := range b.module.InterfaceTables {
		if table.Concrete == object && table.Interface == definition.TypeID {
			return table.ID, nil
		}
	}
	dispatch.Slots = dispatch.Slots[:len(definition.Slots)]
	table := &InterfaceTable{ID: InterfaceTableID(len(b.module.InterfaceTables) + 1), Concrete: object, Interface: definition.TypeID}
	b.module.InterfaceTables = append(b.module.InterfaceTables, table)
	for index, slot := range dispatch.Slots {
		callee, err := fb.interfaceSlotTarget(concrete, slot, b.interfaceSlotFunction(definition.Slots[index].Callee), site)
		if err != nil {
			return 0, err
		}
		table.Slots = append(table.Slots, callee)
	}
	for _, parent := range dispatch.Parents {
		inherited, err := fb.interfaceTable(concrete, parent, site)
		if err != nil {
			return 0, err
		}
		table.Parents = append(table.Parents, inherited)
	}
	return table.ID, nil
}

// interfaceSlotTarget demands the function a table refers to for one slot: the
// implementing method, an adapter around one that does not take the slot's
// allocation context, or the compiler-known text of a type without a ToString.
// Rules: rules/declarations/interfaces.md — § 7.2(6);
// rules/compiler/monomorphization.md — § 9.3.
func (fb *functionBuilder) interfaceSlotTarget(concrete sema.Type, slot sema.InterfaceSlot, declared *Function, site lexer.Token) (FunctionID, error) {
	name := concrete.Name + "." + slot.Name
	if slot.Implicit {
		if selected, ok := fb.owner.analyzer.SelectToString(concrete); ok && selected.Method == nil {
			return fb.owner.interfaceText(concrete, selected.CompilerID, site)
		}
	}
	target, ok := fb.owner.analyzer.InterfaceSlotImplementation(concrete, slot)
	if !ok {
		return "", fb.unsupported("interface slot without a resolved implementation in "+name, site)
	}
	var id FunctionID
	var err error
	switch {
	case slot.Kind != sema.InterfaceSlotMethod:
		id, target, err = fb.demandAccessor(target, concrete, site)
	case isGenericInstance(target):
		var spec *specialization
		if spec, err = fb.owner.demandSpecialization(&ast.CallExpression{Token: site}, target); err == nil {
			id, target = spec.id, spec.function
		}
	case !fb.owner.instanceMethodLowerable(target):
		err = fb.unsupported("instance method "+name+" behind an interface", site)
	default:
		id, err = functionID(target, fb.owner.module.Types), fb.owner.declareImportedCallee(target, site)
	}
	if err != nil {
		return "", err
	}
	if signatureOf(target) != signatureOf(slot.Requirement) {
		return "", fb.unsupported("interface dispatch to "+name+", whose signature differs from its requirement", site)
	}
	switch takes := fb.owner.takesAllocationContext(target); {
	case takes == declared.RequiresAllocationContext:
		return id, nil
	case takes:
		return "", fb.unsupported("interface dispatch to "+name+", which needs an allocation context its requirement rules out", site)
	}
	return fb.owner.interfaceAdapter(id), nil
}

// interfaceSlotFunction finds the declaration of a slot, or nil for any other
// function.
// Rules: rules/declarations/interfaces.md — § 7.2(6).
func (b *builder) interfaceSlotFunction(id FunctionID) *Function {
	if !strings.HasPrefix(string(id), interfaceSlotPrefix) {
		return nil
	}
	for _, fn := range b.module.Functions {
		if fn.ID == id {
			return fn
		}
	}
	return nil
}

// interfaceAdapter registers the table entry around a method that takes no
// allocation context; its body is built when the method is.
// Rules: rules/declarations/interfaces.md — § 7.2(6).
func (b *builder) interfaceAdapter(target FunctionID) FunctionID {
	if !slices.Contains(b.interfaceAdapters, target) {
		b.interfaceAdapters = append(b.interfaceAdapters, target)
	}
	return interfaceAdapterPrefix + target
}

// buildInterfaceAdapters builds every registered adapter: the slot's inputs,
// one call of the method with all but the allocation context, and its result.
// It checks no type and allocates nothing; because it takes a context it does
// not repeat the method's own @noAlloc contract, only that it never allocates.
// Rules: rules/declarations/interfaces.md — § 7.2(6);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56–58.
func (b *builder) buildInterfaceAdapters() error {
	functions := map[FunctionID]*Function{}
	for _, fn := range b.module.Functions {
		functions[fn.ID] = fn
	}
	for _, id := range b.interfaceAdapters {
		target := functions[id]
		if target == nil {
			return fmt.Errorf("interface adapter of %s has no method", id)
		}
		at := target.Location
		fn := &Function{ID: interfaceAdapterPrefix + id, Name: target.Name, ReturnType: target.ReturnType, InterfaceAdapterOf: id, RequiresAllocationContext: true,
			MayAllocate: target.MayAllocate, NoPanic: target.NoPanic, NoPanicSource: target.NoPanicSource, Location: at}
		b.module.Functions = append(b.module.Functions, fn)
		b.forwardCall(fn, target, 0)
	}
	return nil
}

// verifyInterfaceAdapter checks a compiler-made table entry: it only passes
// its inputs, without the allocation context, to the method it names.
// Rules: rules/declarations/interfaces.md — § 7.2(6).
func verifyInterfaceAdapter(fn *Function, functions map[FunctionID]*Function) error {
	if fn.InterfaceAdapterOf == "" {
		return nil
	}
	target := functions[fn.InterfaceAdapterOf]
	if target == nil || target.Extern || target.InterfaceSlot != nil || target.InterfaceAdapterOf != "" || target.RequiresAllocationContext || !fn.RequiresAllocationContext || fn.ID != interfaceAdapterPrefix+target.ID {
		return fmt.Errorf("an interface adapter drops the allocation context around one method")
	}
	if len(fn.Blocks) != 1 || len(fn.Blocks[0].Operations) != 2 || fn.Blocks[0].Operations[0].Callee != target.ID || fn.Blocks[0].Operations[1].Kind != OpReturn ||
		len(fn.Parameters) != len(target.Parameters)+1 || len(fn.Blocks[0].Operations[0].Operands) != len(target.Parameters) {
		return fmt.Errorf("an interface adapter only calls its method and returns")
	}
	for index, operand := range fn.Blocks[0].Operations[0].Operands {
		if operand != fn.Parameters[index+1].Value.ID {
			return fmt.Errorf("an interface adapter passes its parameters in order")
		}
	}
	return nil
}

// signatureOf spells the types a call of the function passes besides its
// receiver.
// Rules: rules/declarations/interfaces.md — § 7.2(6).
func signatureOf(function sema.Function) string {
	parts := make([]string, 0, len(function.Parameters)+1)
	for _, parameter := range function.Parameters {
		parts = append(parts, canonicalSemaType(parameter.Type))
	}
	return strings.Join(append(parts, canonicalSemaType(function.ReturnType)), ";")
}

// interfaceViewArgument converts a reference argument to the view its
// parameter takes: a view of a concrete object, or an upcast of another view.
// The result is a borrow for the call that keeps the source's validity.
// Rules: rules/declarations/interfaces.md — §§ 7.1, 7.2(1), (7);
// rules/memory/borrowing.md — § 11.3.
func (fb *functionBuilder) interfaceViewArgument(value builtValue, expected TypeID, parameter sema.Type, token lexer.Token) (builtValue, bool, error) {
	target, isReference := referenceType(fb.owner.module.Types, expected)
	if !isReference || value.typ == expected || !typeHasKind(fb.owner.module.Types, target.Element, TypeInterface) {
		return value, false, nil
	}
	source, isReference := referenceType(fb.owner.module.Types, value.typ)
	metadata, known := fb.valueReference(value.id)
	if !isReference || !known || target.Mutable && !source.Mutable {
		return value, false, nil
	}
	if metadata.Validity != ReferenceProven {
		return value, true, fb.unsupported("interface view of a reference that is not validated for one call", token)
	}
	object, known := fb.owner.sourceTypeOf(source.Element)
	if !known {
		return value, true, fb.unsupported("interface view of an object without its resolved type", token)
	}
	iface := fb.owner.concreteType(parameter)
	if iface.Element != nil {
		iface = *iface.Element
	}
	op := Operation{Kind: OpInterfaceView, Operands: []ValueID{value.id}, Location: location(token)}
	if source.Element == target.Element {
		// The same interface with less authority is a plain reborrow.
		op.Kind = OpReferenceReborrowShared
	} else if object.Kind == sema.InterfaceType {
		if _, _, err := fb.owner.interfaceDefinition(object, token); err != nil {
			return value, true, err
		}
		path, found := interfaceParentPath(fb.owner.module, source.Element, target.Element)
		if !found {
			return value, true, fb.unsupported("interface view of an unrelated interface", token)
		}
		op.Kind, op.InterfacePath = OpInterfaceUpcast, path
	} else {
		table, err := fb.interfaceTable(object, iface, token)
		if err != nil {
			return value, true, err
		}
		op.InterfaceTable = table
	}
	derived := *metadata
	fb.callBorrows++
	derived.Borrow = firstCallBorrow + fb.callBorrows
	derived.Lifetime = derived.Borrow
	derived.SourceBorrow = metadata.Borrow
	ownership := OwnershipSharedReference
	if target.Mutable {
		ownership = OwnershipMutableReference
	}
	view := fb.newValue(expected, ownership, op.Location)
	op.Results, op.Reference = []Value{view}, &derived
	fb.emit(op)
	fb.recordReference(view.ID, &derived)
	for index := range fb.callReferences {
		// The callee receives the view instead of the reference below it.
		if fb.callReferences[index].argument == value.id {
			fb.callReferences[index].argument = view.ID
		}
	}
	return builtValue{id: view.ID, typ: expected}, true, nil
}

// interfaceParentPath is the path of parent indexes from one interface to
// another that it inherits. Every path reaches the same tables, so the first
// in declared order is taken.
// Rules: rules/declarations/interfaces.md — § 7.2(7).
func interfaceParentPath(module *Module, from, to TypeID) ([]int, bool) {
	definition := interfaceDefinitionOf(module, from)
	if definition == nil {
		return nil, false
	}
	for index, parent := range definition.Parents {
		if parent == to {
			return []int{index}, true
		}
		if rest, found := interfaceParentPath(module, parent, to); found {
			return append([]int{index}, rest...), true
		}
	}
	return nil, false
}

// interfaceDefinitionOf finds the dispatch shape of an interface type.
// Rules: rules/declarations/interfaces.md — § 7.2(3).
func interfaceDefinitionOf(module *Module, id TypeID) *InterfaceDefinition {
	for _, definition := range module.Interfaces {
		if definition != nil && definition.TypeID == id {
			return definition
		}
	}
	return nil
}

// interfaceCallTarget is the slot a call through a view selects: the callee's
// declaration, the requirement as the concrete interface instance states it,
// and the receiver.
// Rules: rules/declarations/interfaces.md — § 7.2(3)–(6).
func (fb *functionBuilder) interfaceCallTarget(call *ast.CallExpression, required sema.Function) (FunctionID, sema.Function, builtValue, ArgumentAction, error) {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok {
		return "", required, builtValue{}, "", fb.unsupported("interface method call without a view", call.Token)
	}
	owner, ok := fb.owner.analyzer.TypeOf(member.Object)
	if !ok {
		return "", required, builtValue{}, "", fb.unsupported("interface method call without the type of its view", call.Token)
	}
	required.Parameters = append([]sema.FunctionParameter(nil), required.Parameters...)
	for index := range required.Parameters {
		required.Parameters[index].Type = fb.owner.concreteType(required.Parameters[index].Type)
	}
	callee, requirement, err := fb.interfaceSlotCall(owner, sema.InterfaceSlotMethod, required, call.Token)
	if err != nil {
		return "", required, builtValue{}, "", err
	}
	receiver, action, err := fb.interfaceReceiver(member.Object, callee)
	return callee.ID, requirement, receiver, action, err
}

// interfaceSlotCall finds the slot of a resolved requirement of a view's
// static interface.
// Rules: rules/declarations/interfaces.md — § 7.2(3)–(4).
func (fb *functionBuilder) interfaceSlotCall(owner sema.Type, kind sema.InterfaceSlotKind, required sema.Function, token lexer.Token) (*Function, sema.Function, error) {
	owner = iteratorReferent(fb.owner.concreteType(owner))
	definition, dispatch, err := fb.owner.interfaceDefinition(owner, token)
	if err != nil {
		return nil, required, err
	}
	index := dispatch.SlotIndex(kind, required)
	if index < 0 {
		return nil, required, fb.unsupported("interface requirement "+required.Name+", which is not dispatched through a view", token)
	}
	for _, function := range fb.owner.module.Functions {
		if function.ID == definition.Slots[index].Callee {
			return function, dispatch.Slots[index].Requirement, nil
		}
	}
	return nil, required, fmt.Errorf("interface slot %s has no declaration", definition.Slots[index].Callee)
}

// interfaceReceiver passes a view as the receiver of one of its slots.
// Rules: rules/declarations/interfaces.md — § 7.2(1)–(2);
// rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 47–48, 59.
func (fb *functionBuilder) interfaceReceiver(object ast.Expression, callee *Function) (builtValue, ArgumentAction, error) {
	expected := callee.Parameters[hiddenParameterCount(callee)].Value.Type
	action, _ := fb.referenceArgumentAction(expected)
	value, err := fb.buildCallReference(object, expected)
	if err != nil {
		return builtValue{}, "", err
	}
	if value.typ != expected {
		return builtValue{}, "", fb.unsupported("interface receiver without a resolved reference pass", expressionToken(object))
	}
	return value, action, nil
}

// interfaceTargets lists the functions the module's tables refer to, which a
// view reaches without naming them in a call.
// Rules: rules/declarations/interfaces.md — § 7.2(5); rules/compiler/linking.md — §§ 13, 35.
func interfaceTargets(module *Module) []FunctionID {
	var ids []FunctionID
	for _, table := range module.InterfaceTables {
		for _, target := range table.Slots {
			ids = append(ids, FunctionID(strings.TrimPrefix(string(target), interfaceAdapterPrefix)))
		}
	}
	return ids
}

// verifyInterfaces checks the interface shapes and tables: every slot has its
// own declaration, a table fills each slot with a function of that contract
// for its concrete type, and names the tables of the same type for the direct
// parents.
// Rules: rules/declarations/interfaces.md — § 7.2; rules/compiler/semantic_ir.md — § 63(6)–(7).
func verifyInterfaces(module *Module, functions map[FunctionID]*Function) error {
	declared := map[FunctionID]bool{}
	for index, definition := range module.Interfaces {
		if definition == nil || !typeHasKind(module.Types, definition.TypeID, TypeInterface) || interfaceDefinitionOf(module, definition.TypeID) != module.Interfaces[index] {
			return fmt.Errorf("interface definition %d does not belong to one interface type", index)
		}
		for position, slot := range definition.Slots {
			callee := functions[slot.Callee]
			if callee == nil || callee.InterfaceSlot == nil || callee.InterfaceSlot.Interface != definition.TypeID || callee.InterfaceSlot.Slot != position {
				return fmt.Errorf("slot %d of interface !%d has no declaration of its own", position, definition.TypeID)
			}
			declared[slot.Callee] = true
		}
		for _, parent := range definition.Parents {
			inherited := interfaceDefinitionOf(module, parent)
			if inherited == nil {
				return fmt.Errorf("interface !%d has an undefined parent !%d", definition.TypeID, parent)
			}
			for _, slot := range inherited.Slots {
				if !slices.ContainsFunc(definition.Slots, func(own InterfaceSlotDefinition) bool { return own.Kind == slot.Kind && own.Name == slot.Name }) {
					return fmt.Errorf("interface !%d lacks the slot %s of its parent !%d", definition.TypeID, slot.Name, parent)
				}
			}
		}
	}
	for _, fn := range module.Functions {
		if fn.InterfaceSlot != nil && !declared[fn.ID] {
			return fmt.Errorf("function %s is the slot of no interface", fn.ID)
		}
	}
	type conformance struct{ concrete, iface TypeID }
	seen := map[conformance]bool{}
	for index, table := range module.InterfaceTables {
		if table == nil || table.ID != InterfaceTableID(index+1) {
			return fmt.Errorf("interface table %d is out of order", index+1)
		}
		definition := interfaceDefinitionOf(module, table.Interface)
		if _, known := module.Types.Lookup(table.Concrete); definition == nil || !known || typeHasKind(module.Types, table.Concrete, TypeInterface, TypeReference) {
			return fmt.Errorf("interface table #%d does not pair a concrete type with an interface", table.ID)
		}
		if key := (conformance{table.Concrete, table.Interface}); seen[key] {
			return fmt.Errorf("interface table #%d repeats a conformance", table.ID)
		} else {
			seen[key] = true
		}
		if len(table.Slots) != len(definition.Slots) || len(table.Parents) != len(definition.Parents) {
			return fmt.Errorf("interface table #%d does not have the shape of its interface", table.ID)
		}
		for position, target := range table.Slots {
			slot := functions[definition.Slots[position].Callee]
			err := verifyInterfaceTarget(module, table, functions[target], slot)
			if err == nil {
				err = verifyInterfaceTargetGuarantees(functions[target], slot, functions)
			}
			if err != nil {
				return fmt.Errorf("interface table #%d slot %d: %w", table.ID, position, err)
			}
		}
		for position, parent := range table.Parents {
			if parent == 0 || int(parent) > len(module.InterfaceTables) {
				return fmt.Errorf("interface table #%d has no table for parent %d", table.ID, position)
			}
			if inherited := module.InterfaceTables[parent-1]; inherited == nil || inherited.Concrete != table.Concrete || inherited.Interface != definition.Parents[position] {
				return fmt.Errorf("interface table #%d names another conformance for parent %d", table.ID, position)
			}
		}
	}
	return nil
}

// verifyInterfaceTarget checks that a function can stand in a slot: it
// receives the concrete object with no more authority than the requirement
// gives, and everything else as the requirement states it.
// Rules: rules/declarations/interfaces.md — §§ 6, 7.2(6).
func verifyInterfaceTarget(module *Module, table *InterfaceTable, target, slot *Function) error {
	if target == nil || target.Extern || target.InterfaceSlot != nil || target.RequiresAllocationContext != slot.RequiresAllocationContext {
		return fmt.Errorf("the target is not a Sec method with the slot's inputs")
	}
	if len(target.Parameters) != len(slot.Parameters) || target.ReturnType != slot.ReturnType {
		return fmt.Errorf("%s does not have the slot's signature", target.ID)
	}
	receiver := hiddenParameterCount(slot)
	object, isReference := referenceType(module.Types, target.Parameters[receiver].Value.Type)
	view, _ := referenceType(module.Types, slot.Parameters[receiver].Value.Type)
	if !isReference || object.Element != table.Concrete || object.Mutable && !view.Mutable {
		return fmt.Errorf("%s does not receive the table's object with the slot's authority", target.ID)
	}
	for index := receiver + 1; index < len(slot.Parameters); index++ {
		if target.Parameters[index].Value.Type != slot.Parameters[index].Value.Type || target.Parameters[index].Consuming != slot.Parameters[index].Consuming {
			return fmt.Errorf("%s does not have the slot's parameter %d", target.ID, index-receiver)
		}
	}
	return nil
}

// verifyInterfaceTargetGuarantees checks the function in a slot against the
// guarantees its requirement declares, from the function's own facts and body:
// a conformance proven for another body does not carry over. Blocking has no
// operation in Semantic IR, so @noBlock stays Sema's proof.
// Rules: rules/declarations/interfaces.md — § 6 Amendment MD-053;
// rules/compiler/semantic_ir.md — § 63(9).
func verifyInterfaceTargetGuarantees(target, slot *Function, functions map[FunctionID]*Function) error {
	if slot.NoAlloc && target.MayAllocate != string(sema.AllocationFree) {
		return fmt.Errorf("%s may allocate, which the requirement %s rules out", target.ID, slot.Name)
	}
	if slot.NoPanic && len(target.Blocks) != 0 {
		if err := verifyNoPanicBlocks(target, target.Blocks, target.Entry, functions, map[FunctionID]bool{target.ID: true}); err != nil {
			return fmt.Errorf("%s behind the requirement %s: %w", target.ID, slot.Name, err)
		}
	}
	return nil
}

// verifyInterfaceSlotGuarantees checks that a slot's effect facts are exactly
// the contract its requirement declares, neither weaker nor strengthened by a
// known implementation.
// Rules: rules/declarations/interfaces.md — § 7 Amendment MD-053;
// rules/compiler/semantic_ir.md — § 63(9).
func verifyInterfaceSlotGuarantees(fn *Function) error {
	declared := fn.InterfaceSlot.Guarantees
	order := []sema.Guarantee{sema.GuaranteeNoAlloc, sema.GuaranteeNoPanic, sema.GuaranteeNoBlock}
	next := 0
	for _, guarantee := range declared {
		at := slices.Index(order[next:], guarantee)
		if at < 0 {
			return fmt.Errorf("an interface slot declares @%s out of the canonical guarantee set", guarantee)
		}
		next += at + 1
	}
	if fn.NoAlloc != slices.Contains(declared, sema.GuaranteeNoAlloc) || fn.NoPanic != slices.Contains(declared, sema.GuaranteeNoPanic) || !fn.NoAlloc && fn.MayAllocate == string(sema.AllocationFree) {
		return fmt.Errorf("an interface slot has other effect facts than its requirement declares")
	}
	return nil
}

// verifyInterfaceSlotFunction checks the declaration of a slot: no body, the
// view as its receiver, and the declared effect contract.
// Rules: rules/declarations/interfaces.md — § 7.2(6).
func verifyInterfaceSlotFunction(module *Module, fn *Function) error {
	if fn.InterfaceSlot == nil {
		return nil
	}
	if fn.Extern || fn.Imported || len(fn.Blocks) != 0 || len(fn.Parameters) <= hiddenParameterCount(fn) || fn.RequiresAllocationContext && fn.NoAlloc {
		return fmt.Errorf("an interface slot is a Sec declaration without a body whose receiver is the view")
	}
	if view, ok := referenceType(module.Types, fn.Parameters[hiddenParameterCount(fn)].Value.Type); !ok || view.Element != fn.InterfaceSlot.Interface {
		return fmt.Errorf("an interface slot receives a view of its interface")
	}
	return verifyInterfaceSlotGuarantees(fn)
}

// verifyInterfaceViewOperation checks a view or an upcast: the table belongs to
// the object's conformance, the path leads to the result's interface, and the
// result is a new borrow with at most the source's authority and its validity.
// Rules: rules/declarations/interfaces.md — § 7.2(1)–(2), (7);
// rules/compiler/semantic_ir.md — § 63(6)–(7).
func verifyInterfaceViewOperation(module *Module, op Operation, values map[ValueID]Value) error {
	source, isReference := referenceType(module.Types, firstOperandType(op, values))
	if len(op.Operands) != 1 || !isReference || len(op.Results) != 1 {
		return fmt.Errorf("invalid %s", op.Kind)
	}
	view, isReference := referenceType(module.Types, op.Results[0].Type)
	if !isReference || !typeHasKind(module.Types, view.Element, TypeInterface) || view.Mutable && !source.Mutable {
		return fmt.Errorf("%s yields a view with at most the authority of its source", op.Kind)
	}
	if op.Kind == OpInterfaceView {
		if op.InterfaceTable == 0 || int(op.InterfaceTable) > len(module.InterfaceTables) || len(op.InterfacePath) != 0 {
			return fmt.Errorf("%s names no dispatch table", op.Kind)
		}
		if table := module.InterfaceTables[op.InterfaceTable-1]; table.Concrete != source.Element || table.Interface != view.Element {
			return fmt.Errorf("%s names the table of another conformance", op.Kind)
		}
	} else {
		at := source.Element
		for _, index := range op.InterfacePath {
			definition := interfaceDefinitionOf(module, at)
			if definition == nil || index < 0 || index >= len(definition.Parents) {
				return fmt.Errorf("%s follows no parent of interface !%d", op.Kind, at)
			}
			at = definition.Parents[index]
		}
		if len(op.InterfacePath) == 0 || op.InterfaceTable != 0 || at != view.Element {
			return fmt.Errorf("%s does not lead to the interface of its result", op.Kind)
		}
	}
	if err := verifyReferenceMetadata(op); err != nil {
		return err
	}
	if op.Reference.Validity != ReferenceProven || op.Reference.SourceBorrow == 0 || op.Reference.SourceBorrow == op.Reference.Borrow {
		return fmt.Errorf("%s derives a new proven borrow from its source borrow", op.Kind)
	}
	return nil
}

// formatInterfaces prints the interface shapes and tables deterministically.
// Rules: rules/compiler/semantic_ir.md — § 108(5).
func formatInterfaces(out *strings.Builder, module *Module) {
	if len(module.Interfaces) == 0 {
		return
	}
	out.WriteString("\n  interfaces {\n")
	for _, definition := range module.Interfaces {
		fmt.Fprintf(out, "    !%d", definition.TypeID)
		for index, slot := range definition.Slots {
			fmt.Fprintf(out, " %d=%s %s", index, slot.Kind, slot.Name)
		}
		for index, parent := range definition.Parents {
			fmt.Fprintf(out, " parent%d=!%d", index, parent)
		}
		out.WriteByte('\n')
	}
	for _, table := range module.InterfaceTables {
		fmt.Fprintf(out, "    table #%d !%d as !%d", table.ID, table.Concrete, table.Interface)
		for index, target := range table.Slots {
			fmt.Fprintf(out, " %d=%q", index, target)
		}
		for index, parent := range table.Parents {
			fmt.Fprintf(out, " parent%d=#%d", index, parent)
		}
		out.WriteByte('\n')
	}
	out.WriteString("  }\n")
}

// interfaceObjectRequest is the transport of the receiver behind a slot: the
// address of the object, as every implementing method takes it. The view's
// table word stays with the caller.
// Rules: rules/declarations/interfaces.md — § 7.2(2), (6); rules/platform/abi.md — § 30.
func (b *builder) interfaceObjectRequest(receiver Parameter) (abi.ValueRequest, error) {
	typ, _ := b.module.Types.Lookup(receiver.Value.Type)
	object := sema.Type{Name: "byte", Kind: sema.UintType}
	fact, ok := b.analyzer.ResolvedReferenceLayoutFactOf(
		sema.Type{Name: "ref byte", Kind: sema.ReferenceType, Element: &object, ReferenceMutable: typ.Mutable},
		referenceRepresentationFacts(receiver.Reference))
	if !ok {
		return abi.ValueRequest{}, fmt.Errorf("the object of a view has no resolved address layout")
	}
	return abi.ValueRequest{TypeIdentity: fact.Requirement, Layout: fact.Layout.ID}, nil
}
