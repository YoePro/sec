package sema

import (
	"sort"

	"sec/internal/lexer"
)

// interfaceViewProperty resolves a property through a borrowed interface view.
// The view knows only the requirement: its type, its accessors and the
// fallibility of its setter, never those of a concrete implementation. An
// interface's own requirement precedes an inherited one, which the interface
// already contains.
// Rules: rules/declarations/interfaces.md — §§ 6, 7.1, 8;
// rules/declarations/properties.md — §§ 4–6.
func (a *Analyzer) interfaceViewProperty(iface Type, name string) (Property, bool) {
	if declared, ok := a.types[iface.Name]; ok && len(iface.TypeArgs) == 0 {
		iface = declared
	}
	for _, required := range iface.InterfaceProperties {
		if required.Name == name {
			property := a.requiredProperty(iface, required, iface)
			property.GetterCallable, property.SetterCallable = constraintAccessors(iface.Name, property)
			return property, true
		}
	}
	return Property{}, false
}

// placeProperty is the property a path names on its receiver type, which may
// be an interface seen through a view.
// Rules: rules/declarations/properties.md — § 8; rules/declarations/interfaces.md — § 7.1.
func (a *Analyzer) placeProperty(owner Type, name string) (Property, bool) {
	if owner.Kind == InterfaceType {
		return a.interfaceViewProperty(owner, name)
	}
	return lookupProperty(owner, name)
}

// interfaceViewPropertyOwner is the interface whose requirement supplied the
// property, if one did.
// Rules: rules/declarations/interfaces.md — § 7.1.
func (a *Analyzer) interfaceViewPropertyOwner(property Property) (Type, bool) {
	accessor := property.GetterCallable
	if accessor == nil {
		accessor = property.SetterCallable
	}
	if accessor == nil {
		return Type{}, false
	}
	owner, ok := a.types[accessor.ImplTarget]
	return owner, ok && owner.Kind == InterfaceType
}

// recordInterfaceAccessorCall records the open invocation of one required
// accessor with every known implementation as a possible target. A property
// requirement declares no effect guarantee, so the caller assumes none.
// Rules: rules/analysis/call_graph.md — "Interfaces", "Open callable contract", § 20;
// rules/declarations/interfaces.md — § 3.1 Amendment MD-053, § 7.
func (a *Analyzer) recordInterfaceAccessorCall(iface Type, property Property, accessor *Function, role string, source lexer.Token) {
	if accessor == nil {
		return
	}
	contract := interfaceInvocationContract(iface, *accessor)
	targets := CallableTargetSet{HasOpenContract: true, OpenContract: contract.ID, Contract: contract}
	seen := map[CallableBodyID]bool{}
	for _, typ := range a.conformingConcreteTypes(iface) {
		implementation, found := a.lookupResolvedProperty(typ, property.Name)
		callable := implementation.GetterCallable
		if role == "set" {
			callable = implementation.SetterCallable
		}
		if !found || callable == nil || implementation.Static != property.Static {
			continue
		}
		a.callGraph.addCallable(*callable)
		if body := callableBodyID(*callable); !seen[body] {
			seen[body] = true
			targets.KnownTargets = append(targets.KnownTargets, body)
		}
	}
	sort.Slice(targets.KnownTargets, func(i, j int) bool { return targets.KnownTargets[i] < targets.KnownTargets[j] })
	a.callGraph.addTargetSetRoleCall(a.currentCallable, targets, source, CallDispatchInterface, CallExecutionSynchronous, "property-"+role)
	a.recordInterfaceInvocationEffects(a.currentCallable, nil, source)
}
