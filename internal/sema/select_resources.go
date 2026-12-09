package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

type selectResource struct {
	Root  string
	Kind  string
	Token lexer.Token
	Place Place
}

// selectExclusiveResource identifies one already-prepared primitive capability.
// Endpoint projections retain canonical Places instead of only aggregate roots.
// Rules: rules/concurrency/select.md — §41; rules/memory/reference_model.md — §§18–20.
func (a *Analyzer) selectExclusiveResource(branch *ast.SelectBranch) (selectResource, bool) {
	if branch != nil && branch.Value != nil && branch.Kind == ast.SelectJoinBranch {
		root, ok := borrowRootName(branch.Value)
		if !ok {
			return selectResource{}, false
		}
		kind := "thread"
		if typ, typed := a.expressionTypes[branch.Value]; typed && isTaskType(typ) || a.symbolIsTask(root) {
			kind = "task"
		}
		return selectResource{Root: root, Kind: kind, Token: branch.Token}, true
	}
	if branch == nil || branch.Value == nil || branch.Kind != ast.SelectOperationBranch {
		return selectResource{}, false
	}
	switch expr := branch.Value.(type) {
	case *ast.AwaitExpression:
		root, ok := borrowRootName(expr.Value)
		if !ok {
			return selectResource{}, false
		}
		return selectResource{Root: root, Kind: "task", Token: branch.Token}, true
	case *ast.CallExpression:
		member, ok := expr.Callee.(*ast.MemberExpression)
		if !ok {
			return selectResource{}, false
		}
		receiverType, ok := a.compilerKnownReceiverType(member.Object)
		receiverType = dereferenceType(receiverType)
		if !ok {
			return selectResource{}, false
		}
		if !isReceiverType(receiverType) && !isSenderType(receiverType) {
			return selectResource{}, false
		}
		place, placed := a.ResolvedPlaceOf(member.Object)
		if !placed {
			place, placed = a.resolvePlace(member.Object)
		}
		if !placed {
			return selectResource{}, false
		}
		if place.Type.Kind == ReferenceType && place.Type.Element != nil {
			place = a.canonicalDereferencePlace(member.Object, place, place.Type)
		}
		root := place.String()
		if identifier, ok := member.Object.(*ast.Identifier); ok {
			root = identifier.Value
		}
		kind := "sender"
		if isReceiverType(receiverType) {
			kind = "receiver"
		}
		return selectResource{Root: root, Kind: kind, Token: branch.Token, Place: place}, true
	}
	return selectResource{}, false
}

// selectMovedMessageResource retains the existing ownership-root check for
// source messages; it does not infer a candidate or commit a pending move.
// Rules: rules/concurrency/select.md — §§9,41–42.
func (a *Analyzer) selectMovedMessageResource(branch *ast.SelectBranch) (selectResource, bool) {
	if branch == nil || branch.Value == nil || branch.Kind != ast.SelectOperationBranch {
		return selectResource{}, false
	}
	call, ok := branch.Value.(*ast.CallExpression)
	if !ok || len(call.Arguments) == 0 {
		return selectResource{}, false
	}
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return selectResource{}, false
	}
	receiverType, ok := a.compilerKnownReceiverType(member.Object)
	receiverType = dereferenceType(receiverType)
	if !ok || !isSenderType(receiverType) {
		return selectResource{}, false
	}
	switch member.Property.Value {
	case "Send", "TrySend", "SendRevocable":
	default:
		return selectResource{}, false
	}
	root, ok := borrowRootName(call.Arguments[0])
	if !ok {
		return selectResource{}, false
	}
	symbol, ok := a.symbols.lookup(root)
	if !ok || !requiresOwnershipTransfer(symbol.Type) {
		return selectResource{}, false
	}
	return selectResource{Root: root, Kind: "message", Token: branch.Token}, true
}

// conflictingSelectResource compares canonical endpoint storage and uses the
// existing binding-root identity for task/join capabilities without Places.
// Fields and constant indexes proven disjoint are independent capabilities;
// possible overlap is rejected conservatively by the canonical relation.
// Rules: rules/concurrency/select.md — §41;
// rules/memory/borrowing.md — Place overlap.
func conflictingSelectResource(resources []selectResource, resource selectResource) (selectResource, bool) {
	for _, previous := range resources {
		conflict := resource.Root == previous.Root
		if resource.Place.Root != "" && previous.Place.Root != "" {
			conflict = placesMayOverlap(resource.Place, previous.Place)
		}
		if conflict {
			return previous, true
		}
	}
	return selectResource{}, false
}
