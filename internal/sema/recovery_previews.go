package sema

import "sec/internal/ast"

// RecoveredCallPreview is a declaration preview of an incomplete call's named
// callee. It carries at most one of the two contracts and never claims that
// the call is valid or that an overload was selected.
// Rules: rules/compiler/parser_recovery.md §§76.2(1),76.4;
// rules/tooling/lsp.md — "Recovery nodes", "Unknown facts".
type RecoveredCallPreview struct {
	Member      *CompilerKnownMember
	Requirement *Function
}

// recordRecoveryPreview publishes read-only editor facts for one node of a
// quarantined operation: the declared type of a valid place, the initializer
// declarations of an incomplete construction and a uniquely named callee
// contract. It resolves names and declarations only. No inference runs, so no
// call, borrow, move, allocation, unsafe or definition evidence arises, and
// the facts live apart from those that analyses and Semantic IR consume.
// Rules: rules/compiler/parser_recovery.md §§15,76.2(1),76.4;
// rules/tooling/lsp.md — "Recovery nodes", "Unknown facts".
func (a *Analyzer) recordRecoveryPreview(node any) {
	switch node := node.(type) {
	case *ast.Identifier, *ast.MemberExpression:
		expression := node.(ast.Expression)
		if typ, ok := a.recoveredPlaceType(expression); ok {
			if a.recoveredTypes == nil {
				a.recoveredTypes = map[ast.Expression]Type{}
			}
			a.recoveredTypes[expression] = typ
		}
	case *ast.NewExpression:
		a.recordRecoveredConstruction(node)
	case *ast.CallExpression:
		a.recordRecoveredCall(node)
	}
}

// recoveredPlaceType reads the declared type of a name or a chain of
// accessible fields and readable properties. Anything else, including a
// malformed or poisoned part, stays unknown rather than guessed.
// Rules: rules/compiler/parser_recovery.md §§76.2(1),76.4;
// rules/foundations/names_scopes_visibility.md — private names.
func (a *Analyzer) recoveredPlaceType(expression ast.Expression) (Type, bool) {
	if expression == nil || a.recoveryInvalid(expression, true) {
		return Type{}, false
	}
	switch expression := expression.(type) {
	case *ast.Identifier:
		symbol, ok := a.symbols.lookup(expression.Value)
		return symbol.Type, ok && symbol.Type.Kind != InvalidType && symbol.Type.Kind != ""
	case *ast.MemberExpression:
		if expression.Property == nil {
			return Type{}, false
		}
		owner, ok := a.recoveredPlaceType(expression.Object)
		if !ok {
			return Type{}, false
		}
		owner = mutexGuardMemberOwner(dereferenceType(owner))
		name := expression.Property.Value
		if field, found := lookupStructField(owner, name); found {
			return field, a.canAccessStructField(owner, name) && field.Kind != InvalidType
		}
		if property, found := a.lookupResolvedProperty(owner, name); found {
			reported := len(a.errors)
			visible := a.checkPropertyVisibility(owner, property, expression.Property.Token)
			a.errors = a.errors[:reported]
			return property.Type, visible && !property.Static && property.HasGetter && property.Type.Kind != InvalidType
		}
	}
	return Type{}, false
}

// recordRecoveredConstruction previews the registered init declarations of an
// incomplete construction whose own type is intact. An unknown, interface or
// compiler-shaped target has no declaration list to preview.
// Rules: rules/declarations/impl.md — §§15.4,15.6;
// rules/tooling/lsp.md — §§4.1(22),13, "Unknown facts".
func (a *Analyzer) recordRecoveredConstruction(expression *ast.NewExpression) {
	if expression.Type == nil || a.recoveryInvalid(expression.Type, true) {
		return
	}
	reported := len(a.errors)
	target, ok := a.resolveType(expression.Type)
	a.errors = a.errors[:reported]
	if !ok || target.Kind == InvalidType || target.Kind == InterfaceType || isShapedMetadataLiteralName(target.Name) {
		return
	}
	a.recordConstructionSignatures(expression, target, a.constructionCandidates(target, a.functions[initFunctionName(target.Name)]))
}

// recordRecoveredCall previews the one contract an incomplete member call can
// name on its receiver: a compiler-known method, or an interface requirement
// that is not overloaded. Ordinary overload sets remain unselected.
// Rules: rules/compiler/compiler_known_members.md — "Lookup order", "LSP";
// rules/declarations/interfaces.md — §§5,6; rules/tooling/lsp.md — "Unknown facts".
func (a *Analyzer) recordRecoveredCall(call *ast.CallExpression) {
	callee, ok := call.Callee.(*ast.MemberExpression)
	if !ok || callee == nil || callee.Property == nil {
		return
	}
	receiver, ok := a.recoveredPlaceType(callee.Object)
	if !ok {
		return
	}
	owner := dereferenceType(receiver)
	preview := RecoveredCallPreview{}
	matches := 0
	for index := range owner.InterfaceMethods {
		if requirement := owner.InterfaceMethods[index]; requirement.Name == callee.Property.Value && !requirement.Static {
			matches++
			preview.Requirement = &requirement
		}
	}
	if matches > 1 {
		return
	}
	if matches == 0 {
		if len(a.functions[owner.Name+"."+callee.Property.Value]) != 0 {
			return
		}
		member, known := compilerKnownMember(receiver, callee.Property.Value, false)
		if !known || member.Kind != CompilerKnownMethod {
			return
		}
		preview.Member = &member
	}
	if a.recoveredCalls == nil {
		a.recoveredCalls = map[*ast.CallExpression]RecoveredCallPreview{}
	}
	a.recoveredCalls[call] = preview
}

// RecoveredTypeOf returns the declared type of a valid place inside an
// operation that parser recovery excluded from analysis. Tooling uses it only
// after ResolvedTypeOf; it is never evidence that the operation is valid.
// Rules: rules/compiler/parser_recovery.md §§76.2(1),76.4;
// rules/tooling/lsp.md — "Recovery nodes", "Snapshots".
func (a *Analyzer) RecoveredTypeOf(expression ast.Expression) (Type, bool) {
	if a == nil || expression == nil {
		return Type{}, false
	}
	typ, ok := a.recoveredTypes[expression]
	return semanticSnapshotType(typ), ok
}

// RecoveredCallPreviewOf returns a detached preview of an incomplete call's
// uniquely named callee contract.
// Rules: rules/compiler/parser_recovery.md §§76.2(1),76.4;
// rules/tooling/lsp.md — "Signature help", "Recovery nodes", "Snapshots".
func (a *Analyzer) RecoveredCallPreviewOf(call *ast.CallExpression) (RecoveredCallPreview, bool) {
	if a == nil || call == nil {
		return RecoveredCallPreview{}, false
	}
	preview, ok := a.recoveredCalls[call]
	if preview.Member != nil {
		member := withSyntheticMetadata(*preview.Member)
		preview.Member = &member
	}
	if preview.Requirement != nil {
		requirement := *preview.Requirement
		requirement.Parameters = append([]FunctionParameter(nil), requirement.Parameters...)
		preview.Requirement = &requirement
	}
	return preview, ok
}
