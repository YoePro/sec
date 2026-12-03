package main

import (
	"sync"

	"sec/internal/ast"
)

// astWalkCache keeps the reflective node and expression walks of the most
// recently queried programs. Every hover, highlight and inlay provider used
// to walk the whole program again; one query now walks each analyzed program
// once. Entries are keyed by the program pointer and its statement count, so
// a program extended after its first walk is walked again.
var astWalkCache struct {
	sync.Mutex
	entries [4]astWalkEntry
	next    int
}

type astWalkEntry struct {
	program     *ast.Program
	statements  int
	nodes       []any
	expressions []ast.Expression
	walkedNodes bool
	walkedExprs bool
}

// astNodesInProgram returns every AST node of program in walk order. The
// returned slice is shared and read-only; its capacity is capped so an
// append by a caller never writes into the cache.
// Rules: rules/tooling/lsp.md — "Responsiveness model".
func astNodesInProgram(program *ast.Program) []any {
	if program == nil {
		return nil
	}
	entry := astWalkEntryFor(program)
	astWalkCache.Lock()
	if entry.walkedNodes {
		nodes := entry.nodes
		astWalkCache.Unlock()
		return nodes[:len(nodes):len(nodes)]
	}
	astWalkCache.Unlock()
	nodes := walkAstNodesInProgram(program)
	astWalkCache.Lock()
	// Another program may have claimed the slot meanwhile.
	if entry.program == program && entry.statements == len(program.Statements) {
		entry.nodes, entry.walkedNodes = nodes, true
	}
	astWalkCache.Unlock()
	return nodes[:len(nodes):len(nodes)]
}

// astExpressionsInProgram returns every expression of program in walk order,
// shared and read-only like astNodesInProgram.
// Rules: rules/tooling/lsp.md — "Responsiveness model".
func astExpressionsInProgram(program *ast.Program) []ast.Expression {
	if program == nil {
		return nil
	}
	entry := astWalkEntryFor(program)
	astWalkCache.Lock()
	if entry.walkedExprs {
		expressions := entry.expressions
		astWalkCache.Unlock()
		return expressions[:len(expressions):len(expressions)]
	}
	astWalkCache.Unlock()
	expressions := walkAstExpressionsInProgram(program)
	astWalkCache.Lock()
	// Another program may have claimed the slot meanwhile.
	if entry.program == program && entry.statements == len(program.Statements) {
		entry.expressions, entry.walkedExprs = expressions, true
	}
	astWalkCache.Unlock()
	return expressions[:len(expressions):len(expressions)]
}

// astWalkEntryFor finds or claims the cache entry of program.
// Rules: rules/tooling/lsp.md — "Responsiveness model".
func astWalkEntryFor(program *ast.Program) *astWalkEntry {
	astWalkCache.Lock()
	defer astWalkCache.Unlock()
	statements := len(program.Statements)
	for index := range astWalkCache.entries {
		entry := &astWalkCache.entries[index]
		if entry.program == program && entry.statements == statements {
			return entry
		}
	}
	entry := &astWalkCache.entries[astWalkCache.next]
	*entry = astWalkEntry{program: program, statements: statements}
	astWalkCache.next = (astWalkCache.next + 1) % len(astWalkCache.entries)
	return entry
}
