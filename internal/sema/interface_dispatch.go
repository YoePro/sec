package sema

import "sort"

// InterfaceSlotKind says which requirement a dispatch slot calls.
type InterfaceSlotKind string

const (
	InterfaceSlotMethod InterfaceSlotKind = "method"
	InterfaceSlotGetter InterfaceSlotKind = "getter"
	InterfaceSlotSetter InterfaceSlotKind = "setter"
)

// InterfaceSlot is one entry of an interface's dispatch table: an instance
// method requirement or one accessor of a property requirement. Requirement is
// the contract every implementation is called through.
// Rules: rules/declarations/interfaces.md — § 7.2(3), (6).
type InterfaceSlot struct {
	Kind        InterfaceSlotKind
	Name        string
	Requirement Function
	// Implicit marks the ToString() every interface value answers although the
	// interface does not require it.
	Implicit bool
}

// InterfaceDispatch is the canonical shape of the tables of one complete
// interface instance: its slots, and the direct parents whose tables a table
// refers to, both in table order.
// Rules: rules/declarations/interfaces.md — § 7.2(2)–(4), (7).
type InterfaceDispatch struct {
	Interface Type
	Slots     []InterfaceSlot
	Parents   []Type
}

// InterfaceDispatchOf resolves the dispatch shape of a complete interface
// instance. The slots of the parents come first, in declared parent order and
// recursively, then the interface's own in source order; a requirement that is
// inherited more than once, or repeated, keeps its first slot. The last slot is
// the universal ToString(), unless the interface requires that member itself.
// Rules: rules/declarations/interfaces.md — §§ 5, 7.2(3)–(4);
// rules/compiler/compiler_known_members.md — § 15(3).
func (a *Analyzer) InterfaceDispatchOf(iface Type) (InterfaceDispatch, bool) {
	if a == nil {
		return InterfaceDispatch{}, false
	}
	iface = dereferenceType(iface)
	if iface.Kind != InterfaceType {
		return InterfaceDispatch{}, false
	}
	iface = a.declaredInterface(iface)
	dispatch := InterfaceDispatch{Interface: iface}
	for _, parent := range iface.Implements {
		inherited, ok := a.InterfaceDispatchOf(parent)
		if !ok {
			return InterfaceDispatch{}, false
		}
		dispatch.Parents = append(dispatch.Parents, inherited.Interface)
		for _, slot := range inherited.Slots {
			if !slot.Implicit {
				dispatch.add(slot)
			}
		}
	}
	for _, slot := range a.ownInterfaceSlots(iface) {
		dispatch.add(slot)
	}
	dispatch.add(InterfaceSlot{Kind: InterfaceSlotMethod, Name: "ToString", Requirement: a.InterfaceToString(), Implicit: true})
	return dispatch, true
}

// InterfaceToString is the contract of ToString() through an interface view:
// the universal member, which guarantees nothing about its effects.
// Rules: rules/compiler/compiler_known_members.md — §§ 15(3), 52.1.
func (a *Analyzer) InterfaceToString() Function {
	return Function{Name: "ToString", ReturnType: compilerKnownResult(a.types["string"], a.types["StringError"])}
}

// declaredInterface is the analyzed declaration of an interface, instantiated
// for the type's arguments; a type may hold a snapshot taken before the
// requirements were resolved.
// Rules: rules/declarations/interfaces.md — §§ 5, 9.
func (a *Analyzer) declaredInterface(iface Type) Type {
	declared, ok := a.types[iface.Name]
	if !ok || declared.Kind != InterfaceType || declared.Module != iface.Module || len(declared.GenericParameters) != len(iface.TypeArgs) {
		return iface
	}
	if len(iface.TypeArgs) != 0 {
		declared.TypeArgs = iface.TypeArgs
		return a.instantiateGenericType(declared)
	}
	return declared
}

// add appends a slot unless the same resolved requirement has one.
// Rules: rules/declarations/interfaces.md — § 7.2(4).
func (d *InterfaceDispatch) add(slot InterfaceSlot) {
	if d.SlotIndex(slot.Kind, slot.Requirement) < 0 {
		d.Slots = append(d.Slots, slot)
	}
}

// SlotIndex finds the slot of a resolved requirement, or -1. Overloads of one
// name are told apart by their parameter types.
// Rules: rules/declarations/interfaces.md — § 7.2(4).
func (d *InterfaceDispatch) SlotIndex(kind InterfaceSlotKind, requirement Function) int {
	for index, slot := range d.Slots {
		if slot.Kind == kind && sameInterfaceOverloadIdentity(slot.Requirement, requirement) {
			return index
		}
	}
	return -1
}

// ownInterfaceSlots lists the dispatched requirements the interface contains,
// in source order with a getter before its setter. Inherited ones are among
// them and are dropped by the caller, which already has their slots. A static
// requirement and one that needs a known Self are never dispatched.
// Rules: rules/declarations/interfaces.md — § 7.2(3)–(4).
func (a *Analyzer) ownInterfaceSlots(iface Type) []InterfaceSlot {
	var slots []InterfaceSlot
	for _, method := range iface.InterfaceMethods {
		if option := method.ReturnType; iface.Intrinsic && option.Name == "Option" && len(option.TypeArgs) == 1 {
			// The registry names Option[T] without its variants.
			method.ReturnType = a.intrinsicGenericType("Option", option.TypeArgs[0])
		}
		if !method.Static && len(method.GenericParameters) == 0 && !requirementNeedsSelf(method) {
			slots = append(slots, InterfaceSlot{Kind: InterfaceSlotMethod, Name: method.Name, Requirement: method})
		}
	}
	for _, required := range iface.InterfaceProperties {
		property := a.requiredProperty(iface, required, Type{Name: interfaceSelfTypeName, Kind: GenericType})
		getter, setter := constraintAccessors(iface.Name, property)
		if required.Static {
			continue
		}
		if getter != nil && !requirementNeedsSelf(*getter) {
			slots = append(slots, InterfaceSlot{Kind: InterfaceSlotGetter, Name: required.Name, Requirement: *getter})
		}
		if setter != nil && !requirementNeedsSelf(*setter) {
			slots = append(slots, InterfaceSlot{Kind: InterfaceSlotSetter, Name: required.Name, Requirement: *setter})
		}
	}
	sort.SliceStable(slots, func(i, j int) bool {
		left, right := slots[i].Requirement.Token, slots[j].Requirement.Token
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		return left.Column < right.Column
	})
	return slots
}

// requirementNeedsSelf reports a requirement whose signature names Self, which
// a view does not know.
// Rules: rules/declarations/interfaces.md — §§ 3.4, 7.2(3).
func requirementNeedsSelf(required Function) bool {
	known := substituteInterfaceSelf(required, Type{Name: "<view>", Kind: StructType, Named: true})
	for index, parameter := range required.Parameters {
		if canonicalTypeIdentity(parameter.Type) != canonicalTypeIdentity(known.Parameters[index].Type) {
			return true
		}
	}
	return canonicalTypeIdentity(required.ReturnType) != canonicalTypeIdentity(known.ReturnType)
}

// InterfaceSlotImplementation is the callable with which a concrete type
// implements a slot: the selected method, instantiated for the type's
// arguments, or the property's accessor, which the caller instantiates. A type
// without its own ToString has no callable for the implicit slot.
// Rules: rules/declarations/interfaces.md — §§ 6, 7.2(6), 8.
func (a *Analyzer) InterfaceSlotImplementation(concrete Type, slot InterfaceSlot) (Function, bool) {
	if a == nil || concrete.Kind == InterfaceType || concrete.Kind == GenericType {
		return Function{}, false
	}
	if slot.Implicit {
		selected, ok := a.SelectToString(concrete)
		if !ok || selected.Method == nil {
			return Function{}, false
		}
		return *selected.Method, true
	}
	if slot.Kind == InterfaceSlotMethod {
		return a.ConstraintMethodOf(concrete, slot.Requirement)
	}
	getter, setter, ok := a.PropertyAccessorsOf(concrete, slot.Name)
	accessor := getter
	if slot.Kind == InterfaceSlotSetter {
		accessor = setter
	}
	if !ok || accessor == nil || accessor.Static {
		return Function{}, false
	}
	return *accessor, true
}
