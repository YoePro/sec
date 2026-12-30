package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// addConstraintProperties gives a generic parameter the properties its
// constraints guarantee. Equal requirements merge into one property with the
// accessors either of them asks for. Requirements that differ stay beside
// each other, and a use of the name is ambiguous.
// Rules: rules/declarations/generics.md — §§ 12, 15;
// rules/declarations/interfaces.md — §§ 6, 9.
func (a *Analyzer) addConstraintProperties(typ *Type, iface Type) {
	for _, required := range iface.InterfaceProperties {
		property := a.requiredProperty(iface, required, Type{Name: typ.Name, Kind: GenericType})
		merged := false
		for index := range typ.Properties {
			known := &typ.Properties[index]
			if known.Name != property.Name || known.Static != property.Static || !sameConcreteType(known.Type, property.Type) ||
				known.HasSetter && property.HasSetter && !sameSetterContract(*known, property) {
				continue
			}
			if !known.HasSetter && property.HasSetter {
				known.HasSetter, known.Fallible, known.Error = true, property.Fallible, property.Error
			}
			known.HasGetter = known.HasGetter || property.HasGetter
			merged = true
			break
		}
		if !merged {
			typ.Properties = append(typ.Properties, property)
		}
	}
	for index := range typ.Properties {
		typ.Properties[index].GetterCallable, typ.Properties[index].SetterCallable = constraintAccessors(typ.Name, typ.Properties[index])
	}
}

// requiredProperty is the property that an interface requirement promises for
// the conforming type self.
// Rules: rules/declarations/interfaces.md — §§ 6, 8.
func (a *Analyzer) requiredProperty(iface Type, required InterfaceProperty, self Type) Property {
	property := Property{
		DeclaringModule: iface.Module, Name: required.Name, Token: required.Token,
		Type:   substituteGenericType(required.Type, map[string]Type{interfaceSelfTypeName: self}),
		Static: required.Static, Fallible: required.SetterFallible,
		HasGetter: required.RequiresGet, HasSetter: required.RequiresSet,
	}
	if required.RequiresSet && required.SetterFallible {
		property.Error = a.interfaceSetterErrorContract(iface, required)
	}
	return property
}

// sameSetterContract reports equal fallibility and error type of two setters.
// Rules: rules/errors/errorhandling.md — § 24.1.
func sameSetterContract(left, right Property) bool {
	if left.Fallible != right.Fallible || (left.Error == nil) != (right.Error == nil) {
		return false
	}
	return left.Error == nil || sameConcreteType(*left.Error, *right.Error)
}

// constraintAccessors describes the accessors a constraint property promises:
// a getter reads a shared receiver and a setter writes a mutable one. They
// have no body; every specialization calls the concrete accessor instead.
// Rules: rules/declarations/properties.md — §§ 4–6; rules/declarations/interfaces.md — § 6.
func constraintAccessors(parameter string, property Property) (getter, setter *Function) {
	accessor := func(kind string, result Type) *Function {
		return &Function{Name: property.Name + "." + kind, Module: property.DeclaringModule, ImplTarget: parameter,
			Static: property.Static, Token: property.Token, ReturnType: result}
	}
	if property.HasGetter {
		getter = accessor("get", property.Type)
		setOpaqueReturnOrigin(getter)
	}
	if property.HasSetter {
		result := Type{Name: "void", Kind: VoidType}
		if property.Fallible && property.Error != nil {
			result = Type{Name: "Result", Kind: ResultType, TypeArgs: []Type{result, *property.Error}}
		}
		setter = accessor("set", result)
		setter.Parameters = []FunctionParameter{{Name: "value", Token: property.Token, Type: property.Type}}
		setter.ReceiverMutable = !property.Static
	}
	return getter, setter
}

// ambiguousConstraintProperty reports a name that two constraints require
// with different contracts.
// Rules: rules/declarations/generics.md — §§ 12, 14.
func ambiguousConstraintProperty(owner Type, name string) bool {
	if owner.Kind != GenericType {
		return false
	}
	found := 0
	for _, property := range owner.Properties {
		if property.Name == name {
			found++
		}
	}
	return found > 1
}

// genericParameterOwner is the generic parameter that expr names, as the
// owner of a static member such as `T.Zero()`. A value of that name wins.
// Rules: rules/declarations/generics.md — § 15; rules/declarations/static.md — § 8.
func (a *Analyzer) genericParameterOwner(expr ast.Expression) (Type, bool) {
	identifier, ok := expr.(*ast.Identifier)
	if !ok {
		return Type{}, false
	}
	if _, value := a.symbols.lookup(identifier.Value); value {
		return Type{}, false
	}
	typ, ok := a.genericTypes[identifier.Value]
	return typ, ok && typ.Kind == GenericType
}

// constrainedStaticCandidates are the static methods the constraints of the
// named generic parameter require under the called name.
// Rules: rules/declarations/generics.md — § 15; rules/declarations/interfaces.md — § 3.4.
func (a *Analyzer) constrainedStaticCandidates(expr *ast.CallExpression) []Function {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return nil
	}
	owner, ok := a.genericParameterOwner(member.Object)
	if !ok {
		return nil
	}
	a.bindDefinition(expressionToken(member.Object), a.genericTypeDefinitions[owner.Name])
	var methods []Function
	for _, constraint := range owner.GenericConstraints {
		for _, requirement := range constraint.Interface.InterfaceMethods {
			if !requirement.Static || requirement.Name != member.Property.Value {
				continue
			}
			requirement = substituteInterfaceSelf(requirement, owner)
			requirement.ImplTarget = owner.Name
			if !containsEquivalentConstraintMethod(methods, requirement) {
				methods = append(methods, requirement)
			}
		}
	}
	return methods
}

// constraintCallOwner is the generic parameter whose constraint supplied the
// called requirement, for an instance call and for a type-qualified one.
// Rules: rules/analysis/call_graph.md — "Open callable contract".
func (a *Analyzer) constraintCallOwner(function Function, receiver Type, isMethodCall bool) (Type, bool) {
	if isMethodCall {
		receiver = dereferenceType(receiver)
		return receiver, receiver.Kind == GenericType
	}
	if !function.Static || function.ImplTarget == "" {
		return Type{}, false
	}
	owner, ok := a.genericTypes[function.ImplTarget]
	return owner, ok && owner.Kind == GenericType
}

// recordConstraintAccessor retains an accessor use on a generic value. The
// template knows no effect guarantee for it, since a property requirement
// cannot declare one; each specialization calls the concrete accessor.
// Rules: rules/compiler/monomorphization.md — §§ 5.4, 12.5;
// rules/declarations/interfaces.md — § 3.1 Amendment MD-053.
func (a *Analyzer) recordConstraintAccessor(owner Type, property Property, role string, token lexer.Token) {
	key := sourceTokenLocation(a.currentFunctionMetadata.Token)
	for _, existing := range a.genericConstraintCalls[key] {
		if sameSourceToken(existing.token, token) && existing.accessor == role {
			return
		}
	}
	a.noteUnknownStaticWrites(a.currentCallable, token, constraintCallReason)
	a.genericConstraintCalls[key] = append(a.genericConstraintCalls[key], genericConstraintCall{
		parameter: owner.Name, method: property.Name, accessor: role, token: token, execution: CallExecutionSynchronous,
	})
	a.recordInterfaceInvocationEffects(a.currentCallable, nil, token)
}

// linkConstraintAccessor adds the concrete accessor of one specialization to
// the call graph and reports whether the concrete type has it.
// Rules: rules/compiler/monomorphization.md — §§ 5.4, 12.5;
// rules/analysis/call_graph.md — § 20.
func (a *Analyzer) linkConstraintAccessor(caller CallableID, concrete Type, call genericConstraintCall) bool {
	property, found := a.lookupResolvedProperty(concrete, call.method)
	if !found {
		return false
	}
	accessor := property.GetterCallable
	if call.accessor == "set" {
		accessor = property.SetterCallable
	}
	if accessor == nil {
		return false
	}
	a.callGraph.addPropertyAccessorCall(caller, accessor, call.token, call.accessor)
	return true
}

// constraintPropertyOwner is the generic parameter whose constraint supplied
// the property, if one did.
// Rules: rules/declarations/generics.md — § 15.
func (a *Analyzer) constraintPropertyOwner(property Property) (Type, bool) {
	accessor := property.GetterCallable
	if accessor == nil {
		accessor = property.SetterCallable
	}
	if accessor == nil {
		return Type{}, false
	}
	owner, ok := a.genericTypes[accessor.ImplTarget]
	return owner, ok && owner.Kind == GenericType
}
