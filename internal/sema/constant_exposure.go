package sema

import (
	"reflect"
	"sec/internal/ast"
)

// constantTracked reports whether Sema may remember the last value written to
// a binding. An immutable binding keeps its value. A mutable one qualifies only
// when every write is a direct assignment this path analyzes: a local or
// parameter with storage of its own, that nothing in the body can write through
// a reference, a raw address, a capture or a method call. A mutable static also
// changes in other functions and keeps its value between calls.
//
// A remembered value removes run-time checks, so a write it misses would let an
// index leave its array.
//
// Rules:
//   - rules/errors/panic.md — § 15.8(1) proof facts and invalidation
//   - rules/memory/borrowing.md — § 15.2(3); mutation authority
//   - rules/declarations/static.md — mutable static storage
func (a *Analyzer) constantTracked(name string) bool {
	symbol, exists := a.symbols.lookup(name)
	if !exists {
		return true
	}
	if symbol.Volatile || symbol.Addressed {
		return false
	}
	if symbol.ImplicitMember {
		return false
	}
	if !symbol.Mutable {
		return true
	}
	return (symbol.Local || symbol.Parameter) && symbol.Module == "" &&
		symbol.Storage != StorageOriginStatic && symbol.Storage != StorageOriginThreadLocal &&
		!a.constantExposed[name]
}

// exposeConstantWrites records the bindings of a body that something other than
// a direct assignment may write, and returns the function that ends the body.
// A nested callable adds to the names of the body around it.
//
// Rules:
//   - rules/memory/borrowing.md — § 15.2(3)
//   - rules/memory/raw_pointers.md — §§ 12, 17(7)
//   - rules/declarations/lambda-functions.md — § 15 capture forms
func (a *Analyzer) exposeConstantWrites(parameters []*ast.Parameter, body *ast.BlockStatement) func() {
	previous := a.constantExposed
	restore := func() { a.constantExposed = previous }
	if body == nil {
		return restore
	}
	exposed := map[string]bool{}
	add := func(names map[string]bool) {
		for name := range names {
			exposed[name] = true
		}
	}
	add(previous)
	function := &ast.FunctionDeclaration{Parameters: parameters, Body: body}
	add(a.implicitlyBorrowedNames(function))
	add(a.methodReceivers(function))
	expose := func(place ast.Expression) {
		if root, ok := expressionRootName(place); ok {
			exposed[root] = true
		}
	}
	walkASTValue(reflect.ValueOf(body), func(node any) {
		switch node := node.(type) {
		case *ast.RefExpression:
			if node != nil && node.Mutable {
				expose(node.Value)
			}
		case *ast.MemberExpression:
			if node != nil && node.Property != nil && node.Property.Value == "Ptr" {
				expose(node.Object)
			}
		case *ast.LambdaExpression:
			for _, capture := range node.Captures {
				if capture.Mode == ast.LambdaCaptureMutableBorrow && capture.Name != nil {
					exposed[capture.Name.Value] = true
				}
			}
		}
	})
	a.constantExposed = exposed
	return restore
}
