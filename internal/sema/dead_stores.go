package sema

import (
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportDeadStores proves redundant whole-local assignments inside straight-line
// regions. Only resolved, unaliased primitive storage and effect-free RHS values
// qualify. A read or control-flow boundary ends a pending proof; no final-store,
// cross-branch, initializer-removal or call-purity assumption is made.
// Rules: rules/tooling/diagnostics.md §§21(1)-(2a),21(7)-(10).
func (a *Analyzer) reportDeadStores(program *ast.Program) {
	eligible := map[BindingID]bool{}
	var blocks []*ast.BlockStatement
	_ = walk.Inspect(program, func(node any) error {
		switch node := node.(type) {
		case *ast.LetStatement:
			if node.Static || node.Address != nil || len(node.Attributes) != 0 || node.Name == nil || !a.userSource(node.Name.Token) {
				break
			}
			binding, known := a.bindingFacts[sourceTokenLocation(node.Name.Token)]
			if known && binding.ID != 0 && binding.Kind == BindingLocal && deadStorePrimitive(binding.Type) {
				eligible[binding.ID] = true
			}
		case *ast.BlockStatement:
			blocks = append(blocks, node)
		}
		return nil
	})
	// An address, capture or delayed use can observe a local through another
	// access path. Exclude its canonical binding for the entire analysis, even
	// when the exposure appears before the region or in a nested body.
	_ = walk.Inspect(program, func(node any) error {
		switch node := node.(type) {
		case *ast.RefExpression:
			a.removeDeadStoreBindings(node.Value, eligible)
		case *ast.PrefixExpression:
			// Prefix forms include move and unsafe. Withhold the
			// proof for their operands rather than guessing their effects.
			a.removeDeadStoreBindings(node.Right, eligible)
		case *ast.LambdaExpression:
			a.removeDeadStoreBindings(node, eligible)
		case *ast.DeferStatement:
			a.removeDeadStoreBindings(node, eligible)
		case *ast.UnsafeStatement:
			a.removeDeadStoreBindings(node, eligible)
		case *ast.AsmStatement:
			a.removeDeadStoreBindings(node, eligible)
		}
		return nil
	})
	for _, block := range blocks {
		a.deadStoresInBlock(block, eligible)
	}
}

// deadStorePrimitive admits only ordinary scalar copies with no nominal
// contracts, ownership transitions, resource cleanup or implicit physical view.
// Rules: rules/tooling/diagnostics.md §21(7); rules/memory/copy_move.md §§3-4.
func deadStorePrimitive(typ Type) bool {
	switch typ.Kind {
	case BoolType, IntType, UintType, FloatType, DecimalType, CharType, RuneType:
		return !typ.Named && !typ.Declared && typ.Unit == "" && len(typ.Contracts) == 0 && TriviallyCopyable(typ) && !destructionIsObservable(typ)
	}
	return false
}

// deadStoreBinding resolves an occurrence to its unique canonical local
// binding. Names and source text alone never establish storage identity.
// Rules: rules/tooling/diagnostics.md §21(1),(7); rules/memory/reference_model.md.
func (a *Analyzer) deadStoreBinding(identifier *ast.Identifier) (ResolvedBinding, bool) {
	definitions := a.definitionTokens[sourceTokenLocation(identifier.Token)]
	if len(definitions) != 1 {
		return ResolvedBinding{}, false
	}
	binding, known := a.bindingFacts[sourceTokenLocation(definitions[0])]
	return binding, known && binding.ID != 0 && binding.Kind == BindingLocal
}

// removeDeadStoreBindings ends candidate proofs for every binding an expression
// may read or expose. Unknown nodes grant no new proof.
// Rules: rules/tooling/diagnostics.md §§21(1),21(7)-(9).
func (a *Analyzer) removeDeadStoreBindings(node any, candidates map[BindingID]bool) {
	_ = walk.Inspect(node, func(node any) error {
		if identifier, ok := node.(*ast.Identifier); ok {
			if binding, known := a.deadStoreBinding(identifier); known {
				delete(candidates, binding.ID)
			}
		}
		return nil
	})
}

// deadStoreValueIsPure supplies a positive absence-of-effects proof for a
// literal or ordinary scalar-local read. Calls, projections, operators,
// conversions and unresolved facts do not qualify merely because they look pure.
// Rules: rules/tooling/diagnostics.md §§21(7)-(9).
func (a *Analyzer) deadStoreValueIsPure(value ast.Expression, eligible map[BindingID]bool) bool {
	typ, known := a.expressionTypes[value]
	if !known || !deadStorePrimitive(typ) {
		return false
	}
	switch value := value.(type) {
	case *ast.IntegerLiteral, *ast.FloatLiteral, *ast.BooleanLiteral, *ast.CharLiteral:
		return true
	case *ast.Identifier:
		binding, known := a.deadStoreBinding(value)
		return known && eligible[binding.ID] && deadStorePrimitive(binding.Type)
	}
	return false
}

// deadStoresInBlock tracks the most recent removable store until a read, a
// boundary or a guaranteed whole-local overwrite. Only the earlier store is
// diagnosed, with the overwriter attached as related source evidence.
// Rules: rules/tooling/diagnostics.md §§9,21(2a),21(7)-(10).
func (a *Analyzer) deadStoresInBlock(block *ast.BlockStatement, eligible map[BindingID]bool) {
	pending := map[BindingID]lexer.Token{}
	for _, statement := range block.Statements {
		assignment, assignmentStatement := statement.(*ast.AssignmentStatement)
		if !assignmentStatement {
			var value ast.Expression
			ordinary := false
			switch statement := statement.(type) {
			case *ast.LetStatement:
				if statement.Name != nil {
					binding, known := a.bindingFacts[sourceTokenLocation(statement.Name.Token)]
					ordinary = known && eligible[binding.ID] && statement.Ownership != ast.OwnershipMove
				}
				value = statement.Value
			case *ast.ExpressionStatement:
				value, ordinary = statement.Expression, true
			case *ast.DiscardStatement:
				value, ordinary = statement.Value, true
			}
			if !ordinary || !a.deadStoreValueIsPure(value, eligible) {
				clear(pending)
			} else {
				a.clearReadDeadStores(value, pending)
			}
			continue
		}
		identifier, wholeLocal := assignment.Target.(*ast.Identifier)
		if !wholeLocal || assignment.Operator != "=" || assignment.Ownership == ast.OwnershipMove {
			clear(pending)
			continue
		}
		binding, known := a.deadStoreBinding(identifier)
		if !known || !binding.Mutable || !eligible[binding.ID] {
			clear(pending)
			continue
		}
		a.clearReadDeadStores(assignment.Value, pending)
		if !a.deadStoreValueIsPure(assignment.Value, eligible) {
			// An effectful or unresolved RHS may fail before the overwrite
			// or observe storage through an unknown boundary. No proof crosses it.
			clear(pending)
			continue
		}
		if previous, exists := pending[binding.ID]; exists {
			endLine, endColumn := previous.EndPosition()
			a.appendError(Error{
				ID: diagnostics.DeadStore, Severity: diagnostics.SeverityError,
				Message:   "value stored in " + binding.Name + " is overwritten before it is read",
				Help:      "Remove the earlier assignment: this local value is overwritten before any read, with no evaluation, ownership, borrow, destruction or volatile effect.",
				Arguments: map[string]string{"binding": binding.Name},
				File:      previous.File, Line: previous.Line, Column: previous.Column, EndLine: endLine, EndColumn: endColumn,
				PreviousFile: identifier.Token.File, PreviousLine: identifier.Token.Line, PreviousColumn: identifier.Token.Column,
				RelatedLabel: "overwriting assignment",
			})
		}
		delete(pending, binding.ID)
		pending[binding.ID] = identifier.Token
	}
}

// clearReadDeadStores consumes all source reads, including call arguments and
// nested expressions, without assuming that any called function is pure.
// Rules: rules/tooling/diagnostics.md §§21(7)-(9).
func (a *Analyzer) clearReadDeadStores(node any, pending map[BindingID]lexer.Token) {
	_ = walk.Inspect(node, func(node any) error {
		if identifier, ok := node.(*ast.Identifier); ok {
			if binding, known := a.deadStoreBinding(identifier); known {
				delete(pending, binding.ID)
			}
		}
		return nil
	})
}
