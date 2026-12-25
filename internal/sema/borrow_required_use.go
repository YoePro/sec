package sema

import (
	"maps"
	"slices"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// requiredBorrowUse finds why holder is still live after the access at from:
// the next place that names it, or the place an enclosing loop comes back to.
// It returns the reason as a diagnostic label.
// Rules: rules/memory/borrowing.md — §§ 8.1(7), (9)-(14), 32(2), 32(4), 32(6).
func (a *Analyzer) requiredBorrowUse(holder string, from lexer.Token) (lexer.Token, string, bool) {
	if a.summaryPass {
		return lexer.Token{}, "", false
	}
	innermost := len(a.statementFrames) - 1
	for level := innermost; level >= 0; level-- {
		frame := a.statementFrames[level]
		if frame.index >= len(frame.block.Statements) {
			continue
		}
		start := frame.index + 1
		if level == innermost {
			start = frame.index
		}
		for _, later := range frame.block.Statements[start:] {
			if forStatementBinds(later, holder) {
				continue
			}
			if use, found := firstMention(later, holder, from); found {
				return use, holder + " is used here, so its borrow is still needed", true
			}
		}
		if level == innermost {
			continue
		}
		switch loop := frame.block.Statements[frame.index].(type) {
		case *ast.WhileStatement, *ast.ForStatement:
			if use, found := firstMention(loop, holder, lexer.Token{}); found && !forStatementBinds(loop, holder) {
				return use, holder + " is used here in the next iteration, so its borrow is still needed", true
			}
		}
	}
	if innermost < 0 || !a.identifierUseOf(a.statementFrames[0].block).deferred[holder] {
		return lexer.Token{}, "", false
	}
	var use lexer.Token
	found := false
	ast.Visit(a.statementFrames[0].block, func(node any) bool {
		switch node.(type) {
		case *ast.DeferStatement, *ast.LambdaExpression:
			if !found {
				use, found = firstMention(node, holder, lexer.Token{})
			}
			return false
		}
		return true
	})
	return use, holder + " is used here when the defer or closure runs, so its borrow is still needed", found
}

// derivedBorrowUse finds the use of another local that refers to the storage
// holder borrows, such as the result of a call that returned the reference.
// Rules: rules/memory/borrowing.md — §§ 8.1(7b), 11, 32(2).
func (a *Analyzer) derivedBorrowUse(holder string, symbol Symbol, from lexer.Token) (lexer.Token, string, bool) {
	origins := a.holderOriginRoots(holder, symbol)
	symbols := maps.Collect(a.symbols.all())
	for _, name := range slices.Sorted(maps.Keys(symbols)) {
		other := symbols[name]
		if name == holder || origins[name] || !other.Local || !mayHoldBorrow(other.Type) {
			continue
		}
		for root := range a.holderOriginRoots(name, other) {
			if !origins[root] {
				continue
			}
			if use, _, found := a.requiredBorrowUse(name, from); found {
				return use, name + " may refer to the same storage and is used here", true
			}
		}
	}
	return lexer.Token{}, "", false
}

// firstMention finds the first identifier called name in node after from.
// Rules: rules/memory/borrowing.md — § 32(8).
func firstMention(node any, name string, from lexer.Token) (lexer.Token, bool) {
	var first lexer.Token
	found := false
	// A member or field name is not a use of a local of the same name.
	members := map[*ast.Identifier]bool{}
	ast.Visit(node, func(node any) bool {
		switch node := node.(type) {
		case *ast.MemberExpression:
			members[node.Property] = true
		case *ast.StructLiteralField:
			members[node.Name] = node.Value != nil
		}
		identifier, named := node.(*ast.Identifier)
		if !named || members[identifier] || identifier.Value != name || from.Line != 0 && !tokenBefore(from, identifier.Token) {
			return true
		}
		if !found || tokenBefore(identifier.Token, first) {
			first, found = identifier.Token, true
		}
		return true
	})
	return first, found
}
