package sema

import (
	"strconv"

	"sec/internal/ast"
	"sec/internal/ast/walk"
)

// closureUse is one appearance of a binding that may hold a closure.
type closureUse struct {
	kind     closureUseKind
	deferred bool
	// into is the binding an initializer copies the closure to; call and
	// argument are where a call receives it.
	into     BindingID
	call     *ast.CallExpression
	argument int
}

type closureUseKind uint8

const (
	closureUsedOtherwise closureUseKind = iota
	closureCalled
	closureLent
	closureMovedToCall
	closureCopied
)

// closureUses are the uses of every binding in one body, with the lambdas
// written directly in it.
type closureUses struct {
	analyzer  *Analyzer
	positions map[ast.Expression]closureUse
	uses      map[BindingID][]closureUse
	bound     map[*ast.LambdaExpression]BindingID
	// deferred bindings are declared in the body of a defer.
	deferred map[BindingID]bool
	lambdas  []*ast.LambdaExpression
}

// closureParameter identifies a parameter of a source callable.
type closureParameter struct {
	callee   sourceTokenKey
	argument int
}

// FrameEnvironments lists the capturing lambdas written directly in a callable
// body whose environment nothing can reach after the scope that made it. Such
// a lambda is called, passed to a known function that neither keeps nor
// returns it, or bound to a local that is only used in those ways. The answer
// is conservative: any other use leaves the lambda out.
//
// A closure that changes its own captures has one environment, so it may be
// called and handed over but never copied, here or by the function that
// receives it.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§ 24-25, 27
//   - rules/analysis/closure_analysis.md — §§ 15, 41
//   - rules/memory/lifetime_analysis.md — § 28
func (a *Analyzer) FrameEnvironments(body *ast.BlockStatement) map[*ast.LambdaExpression]bool {
	stays := map[*ast.LambdaExpression]bool{}
	if a == nil || body == nil {
		return stays
	}
	found := a.closureUsesIn(body)
	for _, lambda := range found.lambdas {
		if len(lambda.Captures) == 0 {
			continue
		}
		single := a.lambdaOwnsState(lambda)
		if id, named := found.bound[lambda]; named {
			stays[lambda] = found.confined(id, single, map[BindingID]bool{}, map[closureParameter]bool{})
			continue
		}
		use := found.positions[lambda]
		stays[lambda] = use.kind == closureCalled || use.kind == closureLent && (!single || a.calleeKeepsOneClosure(use, map[closureParameter]bool{}))
	}
	return stays
}

// closureUsesIn collects how a body uses its bindings. A visit reaches a node
// after its parent, which has named the use.
// Rules: rules/analysis/closure_analysis.md — §§ 15, 41.
func (a *Analyzer) closureUsesIn(body *ast.BlockStatement) *closureUses {
	found := &closureUses{analyzer: a, positions: map[ast.Expression]closureUse{}, uses: map[BindingID][]closureUse{},
		bound: map[*ast.LambdaExpression]BindingID{}, deferred: map[BindingID]bool{}}
	inDefer := map[any]bool{}
	_ = walk.Inspect(body, func(node any) error {
		switch node := node.(type) {
		case *ast.DeferStatement:
			_ = walk.Inspect(node.Body, func(nested any) error {
				inDefer[nested] = true
				return nil
			})
		case *ast.CallExpression:
			found.positions[node.Callee] = closureUse{kind: closureCalled}
			for index, argument := range node.Arguments {
				if !a.callOnlyBorrowsClosure(node, index) {
					continue
				}
				use := closureUse{kind: closureLent, call: node, argument: index}
				if move, moved := explicitMoveArgument(argument); moved {
					use.kind, argument = closureMovedToCall, move.Right
				}
				found.positions[argument] = use
			}
		case *ast.LetStatement:
			if node.Static || node.Value == nil || node.Name == nil {
				return nil
			}
			binding, ok := a.ResolvedBindingOf(node.Name)
			if !ok || binding.Type.Kind != FunctionType {
				return nil
			}
			found.deferred[binding.ID] = inDefer[node]
			found.positions[node.Name] = closureUse{kind: closureCalled} // the declaration itself is no use
			if lambda, literal := a.convertedOperand(node.Value).(*ast.LambdaExpression); literal {
				found.bound[lambda] = binding.ID
			} else {
				found.positions[node.Value] = closureUse{kind: closureCopied, into: binding.ID}
			}
		case *ast.LambdaExpression:
			found.lambdas = append(found.lambdas, node)
		case *ast.Identifier:
			if binding, ok := a.ResolvedBindingOf(node); ok {
				use := found.positions[node]
				use.deferred = inDefer[node]
				found.uses[binding.ID] = append(found.uses[binding.ID], use)
			}
		}
		return nil
	})
	return found
}

// confined reports that no use of a binding lets its closure outlive the
// binding's scope. With single, no use may copy the closure either.
// Rules: rules/declarations/lambda-functions.md — §§ 24-25, 27.
func (u *closureUses) confined(id BindingID, single bool, seen map[BindingID]bool, visited map[closureParameter]bool) bool {
	if seen[id] {
		return true
	}
	seen[id] = true
	for _, use := range u.uses[id] {
		if use.deferred && !u.deferred[id] {
			return false
		}
		switch use.kind {
		case closureCalled:
		case closureLent:
			if single {
				return false
			}
		case closureMovedToCall:
			if single && !u.analyzer.calleeKeepsOneClosure(use, visited) {
				return false
			}
		case closureCopied:
			if single || !u.confined(use.into, single, seen, visited) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// calleeKeepsOneClosure reports that the function a call selects never copies
// the closure it receives in one argument.
// Rules: rules/declarations/lambda-functions.md — § 27.
func (a *Analyzer) calleeKeepsOneClosure(use closureUse, visited map[closureParameter]bool) bool {
	target, known := a.ResolvedCallTarget(use.call)
	key := closureParameter{sourceTokenLocation(target.Function.Token), use.argument}
	if visited[key] {
		return true
	}
	visited[key] = true
	declaration := a.arenaDemandBodies[key.callee]
	if !known || declaration == nil || use.argument >= len(declaration.Parameters) || declaration.Parameters[use.argument].Name == nil {
		return false
	}
	parameter, ok := a.ResolvedBindingOf(declaration.Parameters[use.argument].Name)
	return ok && a.closureUsesIn(declaration.Body).confined(parameter.ID, true, map[BindingID]bool{}, visited)
}

// lambdaOwnsState reports a lambda whose calls change a value it owns.
// Rules: rules/declarations/lambda-functions.md — §§ 18, 27.
func (a *Analyzer) lambdaOwnsState(lambda *ast.LambdaExpression) bool {
	for _, capture := range lambda.Captures {
		if capture.Name != nil && !capture.IsBorrow() && a.LambdaChangesCapture(lambda, capture.Name.Value) {
			return true
		}
	}
	return false
}

// callOnlyBorrowsClosure reports that a call ends every use of the closure in
// one argument: the callee is known, stores it nowhere, and returns nothing
// that could hold it.
// Rules: rules/memory/lifetime_analysis.md — § 28 "Separate compilation and summaries";
// rules/declarations/lambda-functions.md — § 24.
func (a *Analyzer) callOnlyBorrowsClosure(call *ast.CallExpression, index int) bool {
	target, known := a.ResolvedCallTarget(call)
	function := target.Function
	if !known || target.InterfaceContract != nil || target.Arguments != nil || function.Extern || function.Initializer || function.GenericTypePack != "" ||
		index >= len(function.Parameters) || function.Parameters[index].Variadic {
		return false
	}
	if typeContainsFunction(function.ReturnType, map[string]bool{}) || typeContainsGeneric(function.ReturnType, map[string]bool{}) {
		return false
	}
	for _, store := range function.EnvironmentStores {
		if store.Source == "$param:"+strconv.Itoa(index) {
			return false
		}
	}
	return true
}
