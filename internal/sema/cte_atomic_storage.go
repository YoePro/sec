package sema

import (
	"sec/internal/ast"
)

// atomicInitializer is the value Atomic(value) gives static storage: the
// constant of its element, in the element's domain. Only the initializer of a
// static constructs an object this way, directly or in a function it calls.
// Anywhere else an atomic object needs a storage identity that compile-time
// execution does not have, and an atomic operation is never executed there.
// Rules: rules/concurrency/atomics.md — § 11(1), (4);
// rules/compiler/compile_time_evaluation.md — §§ 31–32.
func (x *cteExecutor) atomicInitializer(call *ast.CallExpression) (value DefaultConstant, ok, handled bool) {
	argument, constructor := x.a.atomicConstructorValue(call)
	if !constructor || len(x.statics) == 0 {
		return DefaultConstant{}, false, false
	}
	typ, typed := x.typeOf(call)
	element, atomic := AtomicElementType(typ)
	if !typed || !atomic {
		return DefaultConstant{}, false, false
	}
	if value, ok = x.eval(argument); !ok {
		return DefaultConstant{}, false, true
	}
	value, ok = x.inDomain(value, element, expressionToken(call), "atomic initial value out of range")
	return value, ok, true
}

// atomicConstructorValue is the operand of the constructor Atomic(value). A
// call of any other function that returns an atomic object is not one.
// Rules: rules/concurrency/atomics.md — § 11(1)-(3).
func (a *Analyzer) atomicConstructorValue(expr ast.Expression) (ast.Expression, bool) {
	call, ok := expr.(*ast.CallExpression)
	if !ok || len(call.Arguments) != 1 {
		return nil, false
	}
	callee, ok := call.Callee.(*ast.Identifier)
	if !ok || callee.Value != "Atomic" {
		return nil, false
	}
	if _, constructor := a.AtomicTypeAt(callee.Token.File, callee.Token.Line, callee.Token.Column); !constructor {
		return nil, false
	}
	return call.Arguments[0], true
}
