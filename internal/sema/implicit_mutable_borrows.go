package sema

import (
	"reflect"
	"strings"

	"sec/internal/ast"
)

// implicitlyBorrowedNames returns the bindings a call in the function may write
// through a `ref mut` parameter. The borrow needs no marker at the call
// (borrowing.md § 15.2(3)), and this runs before overloads are selected, so a
// callee counts by its name: one declaration of the name with a `ref mut`
// parameter is enough, and so is a function value.
//
// Rules:
//   - rules/memory/borrowing.md — § 15.2(3)
//   - rules/control-flow/flowcontrol_if.md — § 20
func (a *Analyzer) implicitlyBorrowedNames(function *ast.FunctionDeclaration) map[string]bool {
	borrowed := map[string]bool{}
	bindings := map[string]bool{}
	for _, parameter := range function.Parameters {
		if parameter != nil && parameter.Name != nil {
			bindings[parameter.Name.Value] = true
		}
	}
	walkASTValue(reflect.ValueOf(function.Body), func(node any) {
		if let, ok := node.(*ast.LetStatement); ok && let != nil && let.Name != nil {
			bindings[let.Name.Value] = true
		}
	})
	walkASTValue(reflect.ValueOf(function.Body), func(node any) {
		call, ok := node.(*ast.CallExpression)
		if !ok || call == nil || len(call.Arguments) == 0 {
			return
		}
		if name := callExpressionName(call); !bindings[name] && !a.calleeMayBorrowMutably(name) {
			return
		}
		for _, argument := range call.Arguments {
			if root, ok := expressionRootName(argument); ok {
				borrowed[root] = true
			}
		}
	})
	return borrowed
}

// calleeMayBorrowMutably reports whether some callable the name can select
// takes a `ref mut` parameter. A callable value has no declaration to ask.
// Rules: rules/memory/borrowing.md — § 15.2(3).
func (a *Analyzer) calleeMayBorrowMutably(path string) bool {
	name := path[strings.LastIndex(path, ".")+1:]
	if name == "" {
		return true
	}
	if a.mutablyBorrowingCallables == nil {
		a.mutablyBorrowingCallables = a.collectMutablyBorrowingCallables()
	}
	mutable, declared := a.mutablyBorrowingCallables[name]
	if declared {
		return mutable
	}
	if path != name {
		// A compiler-known member never takes `ref mut` arguments.
		return false
	}
	switch name {
	case "Some", "Ok", "Err":
		// A constructor stores its argument; it borrows nothing.
		return false
	}
	_, isType := a.types[name]
	return !isType
}

// collectMutablyBorrowingCallables maps every function, method, interface
// requirement and function-valued field to whether it may take `ref mut`.
// Rules: rules/memory/borrowing.md — § 15.2(3).
func (a *Analyzer) collectMutablyBorrowingCallables() map[string]bool {
	callables := map[string]bool{}
	add := func(function Function) {
		name := function.Name[strings.LastIndex(function.Name, ".")+1:]
		mutable := false
		for _, parameter := range function.Parameters {
			mutable = mutable || parameter.MutableRef || parameter.Type.Kind == ReferenceType && parameter.Type.ReferenceMutable
		}
		callables[name] = callables[name] || mutable
	}
	for _, overloads := range a.functions {
		for _, function := range overloads {
			add(function)
		}
	}
	for _, typ := range a.types {
		for _, requirement := range typ.InterfaceMethods {
			add(requirement)
		}
		for _, field := range typ.Fields {
			if field.Type.Kind == FunctionType {
				callables[field.Name] = true
			}
		}
	}
	return callables
}
