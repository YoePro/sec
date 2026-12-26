package sema

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// validateGenericParameterConstraints resolves every member of each ordered
// interface-constraint conjunction. Each invalid member receives its own
// declaration-site diagnostic rather than hiding later constraints.
//
// Rules:
//   - rules/declarations/generics.md — §12 "Multiple constraints"
//   - rules/declarations/generics.md — §13 "Constraint resolution"
//   - rules/declarations/generics.md — §33 "Sema requirements"
func (a *Analyzer) validateGenericParameterConstraints(parameters []*ast.GenericParameter) {
	for _, parameter := range parameters {
		if parameter == nil || parameter.Name == nil {
			continue
		}
		for _, reference := range parameter.Constraints {
			if reference == nil || reference.Invalid {
				continue
			}
			name := a.resolveTypeName(reference.Name)
			constraint, ok := a.types[name]
			if !ok {
				a.addErrorAtToken(reference.Token, "unknown generic constraint %s for %s", reference.Name, parameter.Name.Value)
				continue
			}
			// `error` is the compiler-known error category (MD-120 § 2), not an
			// interface; other concrete types stay invalid.
			if constraint.Kind != InterfaceType && constraint.Kind != ErrorRootType {
				a.addErrorAtToken(reference.Token, "generic constraint %s is not an interface", reference.Name)
			}
		}
	}
}

// resolvedGenericParameterConstraints retains all valid interface constraints
// in parameter and source order on a generic callable template. Concrete
// substitution can therefore recheck every conjunct without reconstructing
// the declaration from syntax.
//
// Rules:
//   - rules/declarations/generics.md — §12 "Multiple constraints"
//   - rules/declarations/generics.md — §13 "Constraint resolution"
//   - rules/declarations/generics.md — §33 "Sema requirements"
func (a *Analyzer) resolvedGenericParameterConstraints(parameters []*ast.GenericParameter) []GenericConstraint {
	constraints := []GenericConstraint{}
	for _, parameter := range parameters {
		if parameter == nil || parameter.Name == nil {
			continue
		}
		for _, reference := range parameter.Constraints {
			if reference == nil || reference.Invalid {
				continue
			}
			base, exists := a.types[a.resolveTypeName(reference.Name)]
			if !exists || base.Kind != InterfaceType && base.Kind != ErrorRootType {
				continue
			}
			constraint, ok := a.resolveType(reference)
			if !ok || constraint.Kind != InterfaceType && constraint.Kind != ErrorRootType {
				continue
			}
			constraints = append(constraints, GenericConstraint{
				Parameter: parameter.Name.Value,
				Interface: constraint,
				Token:     reference.Token,
			})
		}
	}
	return constraints
}

// constrainedGenericParameterType exposes exactly the instance methods and
// properties that the parameter's declared interface constraints guarantee. This is a
// compile-time lookup surface; it does not create an interface value or imply
// runtime dispatch.
//
// Rules:
//   - rules/declarations/generics.md — §14 "Constraint satisfaction"
//   - rules/declarations/generics.md — §15 "Operations available on generic parameters"
func (a *Analyzer) constrainedGenericParameterType(parameter *ast.GenericParameter) Type {
	typ := Type{Name: parameter.Name.Value, Kind: GenericType}
	// The declaration fact is not an ordinary type or a runtime pack value. A
	// constraint on the pack holds for each element, which takes the guarantees
	// from here (typePackElementType).
	// Rules: rules/declarations/generics.md — §16A(1–5).
	if parameter.TypePack {
		typ.Kind = GenericTypePackType
	}
	if target, ok := a.implGenericParameterTargets[parameter]; ok {
		typ.GenericConstraints = implTargetParameterConstraints(a.types[target], parameter.Name.Value)
	} else {
		typ.GenericConstraints = a.resolvedGenericParameterConstraints([]*ast.GenericParameter{parameter})
	}
	for _, constraint := range typ.GenericConstraints {
		// `E: error` inhabits the error domain: Result[T, E] is valid and a
		// value of E widens to error (rules/declarations/generics.md § 15A).
		typ.ErrorAssignable = typ.ErrorAssignable || constraint.Interface.Kind == ErrorRootType
		for _, method := range constraint.Interface.InterfaceMethods {
			if method.Static || containsEquivalentConstraintMethod(typ.InterfaceMethods, method) {
				continue
			}
			typ.InterfaceMethods = append(typ.InterfaceMethods, method)
		}
		a.addConstraintProperties(&typ, constraint.Interface)
	}
	return typ
}

// implTargetParameterConstraints returns the resolved conjunction the impl
// target's declaration retained for one of its parameters, in source order.
// An impl target names the declared parameters, so the impl scope gains the
// same guarantees without re-resolving constraint syntax.
//
// Rules:
//   - rules/declarations/generics.md — §8 "Generic impl blocks"
//   - rules/declarations/generics.md — §12 "Multiple constraints"
func implTargetParameterConstraints(target Type, parameter string) []GenericConstraint {
	constraints := []GenericConstraint{}
	for _, constraint := range target.GenericConstraints {
		if constraint.Parameter == parameter {
			constraints = append(constraints, constraint)
		}
	}
	return constraints
}

// containsEquivalentConstraintMethod merges only identical guaranteed method
// requirements; an overload or a different result must remain a separate fact.
// Rules: rules/declarations/generics.md — §§12,15;
// rules/declarations/interfaces.md — "Conformance requirements".
func containsEquivalentConstraintMethod(methods []Function, candidate Function) bool {
	for _, method := range methods {
		if method.Name == candidate.Name &&
			sameInterfaceRequirementSignature(method, candidate) &&
			sameConcreteType(method.ReturnType, candidate.ReturnType) {
			return true
		}
	}
	return false
}

// constrainedGenericMethodCall resolves an instance call through the finite
// member surface carried by a constrained generic parameter. The cloned
// requirement uses the parameter itself as its compile-time receiver so the
// ordinary overload, receiver-capability, and ownership checks remain active.
// This lookup uses the template's declared guarantees, including method-level
// parameters; concrete call-site types do not enlarge that member surface.
// Rules: rules/declarations/generics.md — §§5.6,9,12–15,33;
// rules/compiler/monomorphization.md — §§5.1–5.3.
func (a *Analyzer) constrainedGenericMethodCall(expr *ast.CallExpression) ([]Function, methodReceiverInfo, bool) {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil || a.expressionNamesType(member.Object) {
		return nil, methodReceiverInfo{}, false
	}
	receiver, ok := a.methodCallReceiver(expr)
	if !ok {
		return nil, methodReceiverInfo{}, false
	}
	typ := dereferenceType(receiver.Type)
	if typ.Kind != GenericType {
		return nil, methodReceiverInfo{}, false
	}
	methods := []Function{}
	for _, requirement := range typ.InterfaceMethods {
		if requirement.Static || requirement.Name != member.Property.Value {
			continue
		}
		// `Self` of the requirement is the parameter itself (interfaces.md § 3.4).
		requirement = substituteInterfaceSelf(requirement, typ)
		requirement.ImplTarget = typ.Name
		methods = append(methods, requirement)
	}
	return methods, receiver, len(methods) > 0
}

// validateGenericTypeConstraintArguments verifies every argument against the
// ordered constraints retained by a generic type template. Forwarded parameters
// use their declared guarantees, including those inherited by an impl; concrete
// arguments require explicit, valid interface conformance, never member shape.
//
// Rules:
//   - rules/declarations/generics.md — §8 "Generic impl blocks"
//   - rules/declarations/generics.md — §12 "Multiple constraints"
//   - rules/declarations/generics.md — §14 "Constraint satisfaction"
//   - rules/declarations/generics.md — §25 "Concrete specialization"
//   - rules/declarations/generics.md — §33 "Sema requirements"
func (a *Analyzer) validateGenericTypeConstraintArguments(token lexer.Token, template Type) bool {
	if len(template.GenericConstraints) == 0 {
		return true
	}
	substitution := make(map[string]Type, len(template.GenericParameters))
	for index, parameter := range template.GenericParameters {
		if index < len(template.TypeArgs) {
			substitution[parameter] = template.TypeArgs[index]
		}
	}
	valid := true
	for _, constraint := range template.GenericConstraints {
		argument, exists := substitution[constraint.Parameter]
		if !exists {
			continue
		}
		required := substituteGenericType(constraint.Interface, substitution)
		// An impl reuses the owner's parameters (including their constraints),
		// so a template signature such as Box[T] is checked from those
		// guarantees. Concrete arguments still require explicit conformance.
		// Rules: rules/declarations/generics.md — §§8,14–15,25.
		if genericArgumentGuaranteesConstraint(argument, required) || a.satisfiesGenericConstraint(argument, required) {
			continue
		}
		help := fmt.Sprintf("Use a type with valid explicit conformance to %s, or declare that requirement on a generic argument; member shape alone does not prove conformance.", typeDisplayName(required))
		if required.Kind == ErrorRootType {
			help = "Use error or a declared error type; a generic argument must declare its own [E: error] requirement. The error constraint does not imply copyability or discardability."
		}
		a.addErrorAtTokenWithMetadata(token, diagnostics.GenericTypeConstraintUnsatisfied, help,
			"type %s does not satisfy constraint %s for %s",
			typeDisplayName(argument), typeDisplayName(required), constraint.Parameter)
		valid = false
	}
	return valid
}

// satisfiesGenericConstraint checks a concrete argument: the error category
// admits exactly the arguments Result admits (the error root or a declared
// error type, MD-120 § 3); an interface needs explicit valid conformance.
//
// Rules:
//   - rules/declarations/generics.md — §14 "Constraint satisfaction", §15A
//   - rules/errors/errorhandling.md — §4
func (a *Analyzer) satisfiesGenericConstraint(argument, required Type) bool {
	if required.Kind == ErrorRootType {
		return argument.Kind == ErrorRootType || argument.ErrorAssignable
	}
	return a.hasValidExplicitInterfaceConformance(argument, required)
}
