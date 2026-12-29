package sema

import (
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sort"
)

// validateInterfaceConformance validates explicit concrete conformance and records
// compiler-owned results for tooling.
// Rules: rules/declarations/interfaces.md — §§4–6,12;
// rules/compiler/semantic_ir.md — §109(1–4).
func (a *Analyzer) validateInterfaceConformance() {
	a.resolveInterfaceSetterContracts()
	names := make([]string, 0, len(a.types))
	for name := range a.types {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		typ := a.types[name]
		if typ.Kind == InvalidType || len(typ.Implements) == 0 {
			continue
		}
		if typ.Kind == InterfaceType {
			continue
		}
		for _, iface := range typ.Implements {
			if a.invalidInterfaceInheritance[iface.Name] {
				continue
			}
			a.validateTypeImplementsInterface(typ, iface)
		}
	}
}

// requirementHiddenFrom finds a requirement of iface, its own or an inherited
// one, whose name the module of typ cannot see.
// Rules: rules/declarations/interfaces.md — § 6; rules/foundations/names_scopes_visibility.md — § 12.
func (a *Analyzer) requirementHiddenFrom(typ, iface Type) (string, lexer.Token, bool) {
	hidden := func(name string, token lexer.Token) bool {
		module := iface.Module
		if owner, inherited := a.types[a.interfaceRequirementOwners[sourceTokenLocation(token)]]; inherited {
			module = owner.Module
		}
		return !canAccessDeclaredNameFromModule(name, module, typ.Module)
	}
	for _, required := range iface.InterfaceMethods {
		if hidden(required.Name, required.Token) {
			return required.Name, required.Token, true
		}
	}
	for _, required := range iface.InterfaceProperties {
		if hidden(required.Name, required.Token) {
			return required.Name, required.Token, true
		}
	}
	return "", lexer.Token{}, false
}

// validateTypeImplementsInterface diagnoses incompatible members and publishes
// their structured identities alongside the existing canonical validity check.
// Rules: rules/declarations/interfaces.md — §§4–6,12;
// rules/compiler/semantic_ir.md — §109(1–4).
func (a *Analyzer) validateTypeImplementsInterface(typ Type, iface Type) {
	fact := InterfaceConformanceFact{TypeName: typ.Name, TypeModule: typ.Module, InterfaceName: iface.Name,
		Interface: typeDisplayName(iface), TypeDeclaration: a.typeDefinitionTokens[typ.Name],
		InterfaceDeclaration: a.typeDefinitionTokens[iface.Name],
		Clause:               a.interfaceClauseAnchor(typ, iface, a.typeDefinitionTokens[typ.Name])}
	defer func() {
		fact.State = diagnostics.ProofUnproven
		if a.typeSatisfiesInterfaceRequirements(typ, iface) {
			fact.State = diagnostics.ProofValid
		}
		if len(fact.Failures) > 0 {
			fact.State = diagnostics.ProofInvalid
		}
		// Reused analyzers may retain declaration caches; only declarations
		// recorded in the current program snapshot are tooling evidence.
		if fact.TypeDeclaration.Line > 0 {
			a.interfaceConformanceFacts = append(a.interfaceConformanceFacts, fact)
		}
	}()
	addFailure := func(member string, token lexer.Token, requirement lexer.Token, id string, help string, format string, args ...any) {
		// An inherited requirement names the interface that declares it
		// (interfaces.md § 5): the related location is in that interface.
		if owner := a.interfaceRequirementOwners[sourceTokenLocation(requirement)]; owner != "" && owner != iface.Name {
			inherited := iface.Name + " inherits " + member + " from " + owner + "."
			if help == "" {
				help = inherited
			} else {
				help = inherited + " " + help
			}
		}
		diagnostic := a.addInterfaceConformanceError(token, requirement, id, help, format, args...)
		fact.Failures = append(fact.Failures, InterfaceConformanceFailure{Member: member, Diagnostic: diagnostic})
	}
	clause, hasClause := a.implementsClauseTokens[typ.Name+"\x00"+typeDisplayName(iface)]
	if member, requirement, hidden := a.requirementHiddenFrom(typ, iface); hidden {
		addFailure(member, a.interfaceClauseAnchor(typ, iface, requirement), requirement, diagnostics.InterfaceMemberIncompatible,
			"Only a type in the module that declares the interface can satisfy a requirement that other modules cannot see. Implement it there, or make the requirement public.",
			"type %s cannot implement %s: other modules cannot see its requirement %s", typ.Name, iface.Name, member)
		return
	}
	for _, required := range iface.InterfaceMethods {
		methods := a.functions[typ.Name+"."+required.Name]
		if len(methods) == 0 {
			anchor := required.Token
			if hasClause {
				anchor = clause
			}
			addFailure(required.Name, anchor, required.Token, diagnostics.InterfaceMemberMissing,
				"declare "+implMethodDisplay(substituteInterfaceSelf(required, typ))+" in the impl of "+typ.Name,
				"type %s implements %s but is missing method %s", typ.Name, iface.Name, required.Name)
			continue
		}
		for _, method := range methods {
			if a.hasCompatibleInterfaceMethod(typ, iface, []Function{method}, required) && validDefinitionToken(method.Token) {
				member := a.interfaceMember("method", required.Name, required.Token, method.Token)
				member.RequirementMutable, member.ImplementationMutable, member.Static = required.ReceiverMutable, method.ReceiverMutable, required.Static
				member.Guarantees, member.callable = guaranteeNames(required.EffectGuarantees), callableID(method)
				fact.Members = append(fact.Members, member)
				break
			}
		}
		if !a.hasCompatibleInterfaceMethod(typ, iface, methods, required) {
			method := closestInterfaceCandidate(methods, required)
			// An unresolved type is already diagnosed where it is written;
			// comparing against it would only report a cascade.
			if functionSignatureHasInvalidType(required) || functionSignatureHasInvalidType(method) {
				continue
			}
			anchor := method.Token
			if !validDefinitionToken(anchor) {
				anchor = required.Token
			}
			expected := substituteInterfaceSelf(required, typ)
			help := "interface " + iface.Name + " requires " + interfaceRequirementDisplay(expected)
			if method.Unsafe && !expected.Unsafe {
				help += ". Implement this requirement with a safe method that discharges its caller obligations; adding unsafe at a call site cannot change the interface contract."
			}
			addFailure(required.Name, anchor, required.Token, diagnostics.InterfaceMemberIncompatible,
				help,
				"type %s method %s does not match interface %s: %s", typ.Name, required.Name, iface.Name, interfaceMethodMismatch(method, expected))
		}
	}

	for _, required := range iface.InterfaceProperties {
		property, ok := lookupProperty(typ, required.Name)
		if ok && validDefinitionToken(property.Token) {
			member := a.interfaceMember("property", required.Name, required.Token, property.Token)
			member.Static = required.Static
			fact.Members = append(fact.Members, member)
		}
		if !ok {
			addFailure(required.Name, a.interfaceClauseAnchor(typ, iface, required.Token), required.Token, diagnostics.InterfaceMemberMissing, "declare the property in the impl of "+typ.Name, "type %s implements %s but is missing property %s", typ.Name, iface.Name, required.Name)
			continue
		}
		if !sameConcreteType(property.Type, required.Type) {
			addFailure(required.Name, interfaceMemberAnchor(property.Token, required.Token), required.Token, diagnostics.InterfaceMemberIncompatible, "", "type %s property %s must be %s for interface %s, got %s", typ.Name, required.Name, typeDisplayName(required.Type), iface.Name, typeDisplayName(property.Type))
			continue
		}
		// rules/declarations/properties.md, section 10. Interface
		// conformance includes the static-versus-instance category.
		if property.Static != required.Static {
			requiredKind, actualKind := "instance", "static"
			if required.Static {
				requiredKind, actualKind = "static", "instance"
			}
			addFailure(required.Name, interfaceMemberAnchor(property.Token, required.Token), required.Token, diagnostics.InterfaceMemberIncompatible, "", "type %s property %s must be %s for interface %s, got %s property", typ.Name, required.Name, requiredKind, iface.Name, actualKind)
			continue
		}
		if required.RequiresGet && !property.HasGetter {
			addFailure(required.Name, interfaceMemberAnchor(property.Token, required.Token), required.Token, diagnostics.InterfaceMemberIncompatible, "", "type %s property %s must provide get for interface %s", typ.Name, required.Name, iface.Name)
		} else if required.RequiresGet && getterMutatesReceiver(property) {
			addFailure(required.Name, interfaceMemberAnchor(property.Token, required.Token), required.Token, diagnostics.InterfaceMemberIncompatible,
				"Interface get promises a read through a shared receiver. Compute the value without changing self, or require a mut fn method instead.",
				"type %s property %s getter requires a mutable receiver, but interface %s promises a shared receiver", typ.Name, required.Name, iface.Name)
		}
		if required.RequiresSet && !property.HasSetter {
			addFailure(required.Name, interfaceMemberAnchor(property.Token, required.Token), required.Token, diagnostics.InterfaceMemberIncompatible, "", "type %s property %s must provide set for interface %s", typ.Name, required.Name, iface.Name)
		} else if required.RequiresSet && property.Fallible != required.SetterFallible {
			requiredKind := "infallible"
			actualKind := "fallible"
			if required.SetterFallible {
				requiredKind, actualKind = "fallible", "infallible"
			}
			addFailure(required.Name, interfaceMemberAnchor(property.Token, required.Token), required.Token, diagnostics.InterfaceMemberIncompatible, "", "type %s property %s must provide %s setter for interface %s, got %s setter", typ.Name, required.Name, requiredKind, iface.Name, actualKind)
		} else if contract := a.interfaceSetterErrorContract(iface, required); required.RequiresSet && required.SetterFallible && !setterErrorContractSatisfied(property, contract) {
			addFailure(required.Name, interfaceMemberAnchor(property.Token, required.Token), required.Token, diagnostics.InterfaceMemberIncompatible, "", "type %s property %s setter error %s does not satisfy %s required by interface %s",
				typ.Name, required.Name, typeDisplayName(*property.Error), typeDisplayName(*contract), iface.Name)
		}
	}

	for _, required := range iface.InterfaceEvents {
		event, ok := lookupEvent(typ, required.Name)
		if ok && validDefinitionToken(event.Token) {
			fact.Members = append(fact.Members, a.interfaceMember("event", required.Name, required.Token, event.Token))
		}
		if !ok {
			addFailure(required.Name, a.interfaceClauseAnchor(typ, iface, required.Token), required.Token, diagnostics.InterfaceMemberMissing, "declare the event in the impl of "+typ.Name, "type %s implements %s but is missing event %s", typ.Name, iface.Name, required.Name)
			continue
		}
		if !sameConcreteType(event.Payload, required.Payload) {
			addFailure(required.Name, interfaceMemberAnchor(event.Token, required.Token), required.Token, diagnostics.InterfaceMemberIncompatible, "", "type %s event %s payload must be %s for interface %s, got %s", typ.Name, required.Name, typeDisplayName(required.Payload), iface.Name, typeDisplayName(event.Payload))
		}
	}
}

// hasCompatibleInterfaceMethod checks the substituted signature and receiver contract.
// Rules: rules/declarations/interfaces.md — §§6,9;
// rules/declarations/generics.md — §§8–10,14,22.
func (a *Analyzer) hasCompatibleInterfaceMethod(typ Type, iface Type, methods []Function, required Function) bool {
	_, found := a.compatibleInterfaceMethod(typ, methods, required)
	return found
}

// compatibleInterfaceMethod selects the one method, instantiated for the
// owner's arguments, that satisfies a requirement.
// Rules: rules/declarations/interfaces.md — §§6,9;
// rules/declarations/generics.md — §§8–10,14,22.
func (a *Analyzer) compatibleInterfaceMethod(typ Type, methods []Function, required Function) (Function, bool) {
	required = substituteInterfaceSelf(required, typ)
	for _, method := range methods {
		// Bind only the owner. A method-local template cannot become a finite
		// interface witness by inferring or dropping its own parameter list.
		if len(method.GenericParameters) != 0 || method.GenericTypePack != "" {
			continue
		}
		// The execution contract belongs to the implementation's template, not to
		// the signature an owner instance selects.
		template := method
		method = a.instantiateGenericImplMethod(method, methodReceiverInfo{Type: typ})
		// Two unresolved types prove nothing about each other.
		if functionSignatureHasInvalidType(method) || functionSignatureHasInvalidType(required) {
			continue
		}
		if a.interfaceExecutionRequirementsCompatible(template, required) &&
			compatibleInterfaceMethodSignature(method, required) &&
			method.Static == required.Static &&
			(required.ReceiverMutable || !method.ReceiverMutable) &&
			sameConcreteType(method.ReturnType, required.ReturnType) {
			return method, true
		}
	}
	return Function{}, false
}

// ConstraintMethodOf resolves an interface requirement called on a generic
// parameter to the method the concrete argument implements it with. The
// template's selected requirement stays the contract: no other overload or
// member of the argument is considered. An interface argument has no static
// implementation.
// Rules: rules/compiler/monomorphization.md — §§5.3,10.2–10.3;
// rules/compiler/generics_lowering.md — §§3–4.
func (a *Analyzer) ConstraintMethodOf(argument Type, required Function) (Function, bool) {
	if a == nil || argument.Kind == InterfaceType || argument.Kind == GenericType || argument.Kind == ReferenceType {
		return Function{}, false
	}
	return a.compatibleInterfaceMethod(argument, a.functions[argument.Name+"."+required.Name], required)
}

// getterMutatesReceiver reports a getter whose body needs a mutable self.
// Rules: rules/declarations/interfaces.md — §§ 6, 8;
// rules/declarations/properties.md — § 11.
func getterMutatesReceiver(property Property) bool {
	return !property.Static && property.GetterCallable != nil && property.GetterCallable.ReceiverMutable
}
