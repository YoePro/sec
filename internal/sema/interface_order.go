package sema

import (
	"maps"

	"sec/internal/ast"
)

// analyzeInterfaceDeclarations resolves every interface after the interfaces
// it implements, so inherited requirements never depend on source or module
// order. Members of an inheritance cycle are resolved last and diagnosed.
// Rules: rules/declarations/interfaces.md — §§ 5, 9;
// rules/foundations/names_scopes_visibility.md — § 18 Forward references.
func (a *Analyzer) analyzeInterfaceDeclarations(program *ast.Program) {
	a.pendingInterfaces = map[string]bool{}
	for _, statement := range program.Statements {
		if iface, ok := statement.(*ast.InterfaceDeclaration); ok && iface != nil && iface.Name != nil {
			a.pendingInterfaces[iface.Name.Value] = true
		}
	}
	done := map[*ast.InterfaceDeclaration]bool{}
	pass := func(ready func(*ast.InterfaceDeclaration) bool) (progress, waiting bool) {
		a.withProgramModules(program, func(statement ast.Statement) {
			iface, ok := statement.(*ast.InterfaceDeclaration)
			if !ok || iface == nil || done[iface] {
				return
			}
			if !ready(iface) {
				waiting = true
				return
			}
			done[iface], progress = true, true
			a.analyzeInterfaceDeclaration(iface)
			if iface.Name != nil {
				delete(a.pendingInterfaces, iface.Name.Value)
			}
		})
		return progress, waiting
	}
	for progress, waiting := true, true; progress && waiting; {
		progress, waiting = pass(a.interfaceParentsResolved)
	}
	pass(func(*ast.InterfaceDeclaration) bool { return true })
	a.validateInterfaceInheritanceCycles(program)
}

// interfaceParentsResolved reports that no interface named in the implements
// clause still awaits its own requirements.
// Rules: rules/declarations/interfaces.md — § 5.
func (a *Analyzer) interfaceParentsResolved(iface *ast.InterfaceDeclaration) bool {
	for _, parent := range iface.Implements {
		if parent != nil && a.pendingInterfaces[a.types[parent.Name].Name] {
			return false
		}
	}
	return true
}

// refreshInterfaceInstances completes generic interfaces that requirement
// signatures named before their declaration was resolved, from one snapshot of
// the finished templates, and lets later uses instantiate the final ones.
// Rules: rules/declarations/interfaces.md — §§ 6, 9;
// rules/declarations/generics.md — § 22.
func (a *Analyzer) refreshInterfaceInstances() {
	forget := func() {
		maps.DeleteFunc(a.genericTypeInstances, func(_ genericInstanceKey, typ Type) bool { return typ.Kind == InterfaceType })
	}
	forget()
	templates := map[string]Type{}
	for name, typ := range a.types {
		if typ.Kind == InterfaceType {
			templates[name] = typ
		}
	}
	complete := func(typ Type) Type { return a.completeInterfaceInstance(typ, templates) }
	for name, iface := range templates {
		iface.InterfaceMethods = refreshedMethods(iface.InterfaceMethods, complete)
		a.types[name] = iface
	}
	for name, group := range a.functions {
		a.functions[name] = refreshedMethods(group, complete)
	}
	forget()
}

// refreshedMethods rewrites the parameter and result types of a method group.
// Rules: rules/declarations/interfaces.md — § 6.
func refreshedMethods(group []Function, refresh func(Type) Type) []Function {
	out := make([]Function, len(group))
	for index, method := range group {
		method.Parameters = append([]FunctionParameter(nil), method.Parameters...)
		for at := range method.Parameters {
			method.Parameters[at].Type = refresh(method.Parameters[at].Type)
		}
		method.ReturnType = refresh(method.ReturnType)
		out[index] = method
	}
	return out
}

// completeInterfaceInstance instantiates each generic interface inside typ
// from its finished template.
// Rules: rules/declarations/interfaces.md — § 9.
func (a *Analyzer) completeInterfaceInstance(typ Type, templates map[string]Type) Type {
	if typ.Element != nil {
		element := a.completeInterfaceInstance(*typ.Element, templates)
		typ.Element = &element
	}
	if len(typ.TypeArgs) != 0 {
		arguments := make([]Type, len(typ.TypeArgs))
		for index, argument := range typ.TypeArgs {
			arguments[index] = a.completeInterfaceInstance(argument, templates)
		}
		typ.TypeArgs = arguments
	}
	if template, declared := templates[typ.Name]; declared && typ.Kind == InterfaceType && len(typ.TypeArgs) != 0 && len(template.GenericParameters) == len(typ.TypeArgs) {
		template.TypeArgs = typ.TypeArgs
		return a.instantiateGenericType(template)
	}
	return typ
}
