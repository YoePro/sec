package semantic

import (
	"fmt"
	"slices"

	"sec/internal/lexer"
	"sec/internal/sema"
)

const interfaceTextPrefix = "interface-text:"

// interfaceText is one concrete type behind a view that has no ToString of its
// own, and the compiler-known member that gives its text.
// Rules: rules/compiler/compiler_known_members.md — §§ 15(3), 54-61A.
type interfaceText struct {
	id         FunctionID
	concrete   sema.Type
	compilerID string
	site       lexer.Token
}

// interfaceText registers the table entry that gives the compiler-known text of
// a concrete type; its body is built with the adapters.
// Rules: rules/compiler/compiler_known_members.md — § 15(3);
// rules/declarations/interfaces.md — § 7.2(6).
func (b *builder) interfaceText(concrete sema.Type, compilerID string, site lexer.Token) (FunctionID, error) {
	object, err := b.internType(concrete)
	if err != nil {
		return "", locateUnsupportedType(err, site)
	}
	text := interfaceText{id: interfaceTextPrefix + FunctionID(canonicalSemaType(concrete)), concrete: concrete, compilerID: compilerID, site: site}
	kind := formattedScalar(compilerID)
	if compilerID != "CKM-TOSTRING-VALUE" && !typeHasKind(b.module.Types, scalarCarrier(b.module.Types, object), kind) {
		return "", &UnsupportedFeatureError{Feature: "ToString() of " + concrete.Name + " behind an interface", Package: b.maxPackage, Location: location(site)}
	}
	if !slices.ContainsFunc(b.interfaceTexts, func(known interfaceText) bool { return known.id == text.id }) {
		b.interfaceTexts = append(b.interfaceTexts, text)
	}
	return text.id, nil
}

// scalarCarrier drops the nominal wrappers of a type.
// Rules: rules/types/layout.md — § 18.
func scalarCarrier(types *TypeTable, id TypeID) TypeID {
	for {
		typ, ok := types.Lookup(id)
		if !ok || typ.Kind != TypeNamed {
			return id
		}
		id = typ.Base
	}
}

// buildInterfaceTexts builds every registered text: it receives the object
// through the slot's shared reference and observes it once.
// Rules: rules/compiler/compiler_known_members.md — §§ 15(3), 54-61A;
// rules/declarations/interfaces.md — § 7.2(6).
func (b *builder) buildInterfaceTexts() error {
	for _, text := range b.interfaceTexts {
		object, err := b.internType(text.concrete)
		if err != nil {
			return err
		}
		returned, err := b.internType(b.analyzer.InterfaceToString().ReturnType)
		if err != nil {
			return err
		}
		carrier, _ := b.module.Types.Lookup(returned)
		at := location(text.site)
		fn := &Function{ID: text.id, Name: text.concrete.Name + ".ToString", ReturnType: returned, InterfaceTextOf: object, MayAllocate: string(sema.AllocationMayAllocate), Location: at}
		b.module.Functions = append(b.module.Functions, fn)
		fb := &functionBuilder{owner: b, fn: fn, bindings: map[sema.BindingID]binding{}, references: map[ValueID]*ReferenceMetadata{}, nextStorage: 1, nextMatch: 1, nextLoop: 1}
		context := fb.newValue(b.module.Types.InternAllocationContext(), OwnershipCompilerTemporary, at)
		fn.RequiresAllocationContext = true
		fb.allocationContext = &AllocationContextFacts{Value: context.ID, Origin: ContextPropagated}
		self := fb.newValue(b.module.Types.Intern(Type{Kind: TypeReference, Element: object}), OwnershipSharedReference, at)
		borrow := packReference(packIdentity+uint32(self.ID), sema.ReferenceProvenanceParameter, "caller-owned-borrow")
		fn.Parameters = []Parameter{
			{Name: "$context", Value: context, HiddenAllocationContext: true, Location: at},
			{Name: "self", Value: self, Reference: borrow, Location: at},
		}
		fb.recordReference(self.ID, borrow)
		entry := fb.newBlock()
		fn.Entry, fb.current = entry.ID, entry
		var result builtValue
		if text.compilerID == "CKM-TOSTRING-VALUE" && text.concrete.Kind != sema.EnumType {
			result = fb.okText(sema.TypeSummary(text.concrete), carrier.Success, returned, at)
		} else {
			place, err := fb.receiverReferentPlace(builtValue{id: self.ID, typ: self.Type}, text.site)
			if err != nil {
				return err
			}
			value := fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: at}, object)
			if text.concrete.Kind == sema.EnumType {
				if result, err = fb.buildEnumToString(value, carrier, returned, text.site); err != nil {
					return err
				}
			} else {
				result = fb.formatScalar(value, text.compilerID, carrier, returned, at)
			}
		}
		fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{result.id}, Location: at})
		if !materializes(fn) {
			fn.MayAllocate = string(sema.AllocationFree)
		}
	}
	return nil
}

// materializes reports a body that makes a text at runtime.
// Rules: rules/compiler/compiler_known_members.md — §§ 61A(4), 62.
func materializes(fn *Function) bool {
	for _, block := range fn.Blocks {
		if slices.ContainsFunc(block.Operations, func(op Operation) bool { return op.Kind == OpStringMaterialize }) {
			return true
		}
	}
	return false
}

// verifyInterfaceText checks a compiler-made text entry: it takes the slot's
// context and the object it describes, and calls nothing.
// Rules: rules/compiler/compiler_known_members.md — § 15(3);
// rules/declarations/interfaces.md — § 7.2(6).
func verifyInterfaceText(module *Module, fn *Function) error {
	if fn.InterfaceTextOf == 0 {
		return nil
	}
	if fn.Extern || fn.Imported || fn.InterfaceSlot != nil || fn.InterfaceAdapterOf != "" || !fn.RequiresAllocationContext || len(fn.Parameters) != 2 || len(fn.Blocks) == 0 {
		return fmt.Errorf("an interface text is a private function of the slot's context and its object")
	}
	if object, ok := referenceType(module.Types, fn.Parameters[1].Value.Type); !ok || object.Mutable || object.Element != fn.InterfaceTextOf {
		return fmt.Errorf("an interface text receives a shared reference to the type it describes")
	}
	if carrier, ok := module.Types.Lookup(fn.ReturnType); !ok || carrier.Kind != TypeResult || !typeHasKind(module.Types, carrier.Success, TypeString) {
		return fmt.Errorf("an interface text returns Result[string, StringError]")
	}
	if len(calleesOf(fn.Blocks)) != 0 {
		return fmt.Errorf("an interface text calls no function")
	}
	return nil
}
