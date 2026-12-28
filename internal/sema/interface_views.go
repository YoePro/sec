package sema

import (
	"fmt"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// borrowedInterfaceView reports whether a call argument of type actual can be
// passed to a borrowed interface view parameter of type expected (`ref I` or
// `ref mut I` with I an interface, including a fully instantiated generic
// interface such as Iterator[int]). The argument's concrete type must have a
// valid explicit conformance to I, possibly through interface inheritance, or
// already be a view of an interface that includes I; a matching set of member
// names is never sufficient. A shared reference never becomes an exclusive
// view. An owned argument is borrowed at the call site by the ordinary
// implicit call-site borrow, whose mutability and lifetime checks still apply.
//
// Rules:
//   - rules/declarations/interfaces.md — § 4, § 5, § 7.1 "Borrowed interface views"
//   - rules/corrections/applied/md057-interface-iterator-parameters-correction-20261017.md — §§ 1–2, 7.1–7.2
func (a *Analyzer) borrowedInterfaceView(expected, actual Type) bool {
	if expected.Kind != ReferenceType || expected.Element == nil || expected.Element.Kind != InterfaceType {
		return false
	}
	if actual.Kind == ReferenceType && expected.ReferenceMutable && !actual.ReferenceMutable {
		return false
	}
	concrete := dereferenceType(actual)
	if concrete.Kind == ReferenceType || concrete.Kind == InvalidType {
		return false
	}
	// A constrained parameter is a concrete type with that explicit conformance
	// in every specialization (interfaces.md § 9; generics.md § 14).
	if concrete.Kind == GenericType {
		for _, constraint := range concrete.GenericConstraints {
			if interfaceIncludesConstraint(constraint.Interface, *expected.Element, map[string]bool{}) {
				return true
			}
		}
		return false
	}
	return a.hasValidExplicitInterfaceConformance(concrete, *expected.Element)
}

// conformingViewArgument lets generic inference read a concrete argument of a
// generic interface view parameter (`ref mut Sink[E]`) through its explicit
// conformance: when exactly one declared `implements` of that interface is
// compatible with the arguments known so far, inference sees that instantiation.
// With zero or several candidates the argument is returned unchanged, so
// inference fails instead of guessing. The later ordinary view check decides
// validity.
//
// Rules:
//   - rules/declarations/interfaces.md — § 9 (MD-120)
//   - rules/declarations/generics.md — § 18
func (a *Analyzer) conformingViewArgument(parameter, argument Type, known map[string]Type) Type {
	view := parameter
	if view.Kind == ReferenceType && view.Element != nil {
		view = *view.Element
	}
	concrete := dereferenceType(argument)
	if view.Kind != InterfaceType || len(view.TypeArgs) == 0 || concrete.Kind == InterfaceType || concrete.Kind == ReferenceType {
		return argument
	}
	conformances := a.declaredConformances(concrete)
	if concrete.Kind == GenericType {
		conformances = nil
		for _, constraint := range concrete.GenericConstraints {
			conformances = append(conformances, constraint.Interface)
		}
	}
	var selected *Type
	for index := range conformances {
		declared := conformances[index]
		if declared.Name != view.Name || declared.Module != view.Module {
			continue
		}
		trial := make(map[string]Type, len(known))
		for name, typ := range known {
			trial[name] = typ
		}
		if !inferGenericTypeSubstitution(view, declared, trial) {
			continue
		}
		if selected != nil {
			return argument
		}
		selected = &conformances[index]
	}
	if selected == nil {
		return argument
	}
	if argument.Kind == ReferenceType {
		result := argument
		element := *selected
		result.Element = &element
		return result
	}
	return *selected
}

// rejectInterfaceByValueParameter reports a parameter that has an interface
// type by value. An interface is a contract and no owned type, so such a
// parameter is neither a borrowed view, an implicit generic nor a boxed value
// (MD-107). The help names the forms that say which one is meant.
//
// Rules:
//   - rules/declarations/interfaces.md — § 7
//   - rules/control-flow/flowcontrol_for.md — § 37.1
func (a *Analyzer) rejectInterfaceByValueParameter(name string, typ Type, token lexer.Token) bool {
	if typ.Kind != InterfaceType {
		return false
	}
	display := typeDisplayName(typ)
	if name == "" {
		a.addErrorAtTokenWithMetadata(token, diagnostics.InterfaceByValueParameter,
			fmt.Sprintf("Write `ref %s` or `ref mut %s` for a borrowed view.", display, display),
			"a function type cannot take interface type %s by value; an interface is not an owned type", display)
		return true
	}
	borrow := fmt.Sprintf("`%s: ref %s` or `%s: ref mut %s`", name, display, name, display)
	if isIteratorInterface(typ) {
		// Advancing an iterator changes it, so a shared view is no use.
		borrow = fmt.Sprintf("`%s: ref mut %s`", name, display)
	}
	parameter := "T"
	if name == "T" {
		parameter = "U"
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.InterfaceByValueParameter,
		fmt.Sprintf("Borrow the object as %s, or take a concrete value through a named generic parameter, `[%s: %s](%s: %s)`.", borrow, parameter, display, name, parameter),
		"parameter %q cannot have interface type %s by value; an interface is not an owned type", name, display)
	return true
}
