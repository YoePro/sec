package parser

import "sec/internal/lexer"

// grammarLayout identifies the closed set of layout-sensitive grammar choices.
// Ordinary productions consume whitespace freely. Recovery may use source-line
// geometry to find siblings, but that is not permission to restrict valid syntax.
// Rules: rules/foundations/lexical_structure.md §§3–4;
// rules/foundations/grammar.md §§17(3),21(2),26(2),46(3),61A(2),69.1,76(2),78(1),85(3),91(2).
type grammarLayout uint8

const (
	layoutJoin grammarLayout = iota
	layoutUnsafeCall
	layoutRangeUpperBound
	layoutQuantityBody
	layoutAttachedExpression
	layoutStructLiteralItem
	layoutEnumItem
	layoutRegisterItem
	layoutUnitDeclarationSuffix
	layoutUnitMetadataValue
	layoutOpaqueDeclarationSuffix
	layoutDereferenceStatement
)

// allowsGrammarLayout centralizes the grammar's explicit line/attachment
// exceptions. It uses the end of the preceding token, so multiline literals
// cannot create a separator in the middle of an item. Callers still establish
// the token kinds and structural grammar context.
// Rules: rules/foundations/grammar.md §§17(3),21(2),26(2),46(3),61A(2),69.1,76(2),78(1),85(3),91(2);
// rules/compiler/parser_recovery.md §26 — declaration-header boundaries.
func allowsGrammarLayout(context grammarLayout, previous, next lexer.Token) bool {
	switch context {
	case layoutJoin, layoutUnsafeCall, layoutRangeUpperBound, layoutQuantityBody,
		layoutUnitDeclarationSuffix, layoutUnitMetadataValue, layoutOpaqueDeclarationSuffix:
		return sameSourceLine(previous, next)
	case layoutAttachedExpression:
		return sourceTokensTouch(previous, next)
	case layoutStructLiteralItem, layoutEnumItem, layoutRegisterItem, layoutDereferenceStatement:
		return startsLaterSourceLine(previous, next)
	default:
		return false
	}
}

// sameSourceLine compares a following token with the actual ending line of its
// predecessor. This geometric predicate is also used for bounded malformed-
// source recovery; it does not itself impose a grammatical line restriction.
// Rules: rules/compiler/parser_recovery.md §§7.2,21,73;
// rules/foundations/lexical_structure.md §§2–4,14.2.
func sameSourceLine(previous, next lexer.Token) bool {
	line, _ := previous.EndPosition()
	return previous.File == next.File && line == next.Line
}

// startsLaterSourceLine recognizes a break after the complete preceding token,
// including raw strings and comments with physical line breaks.
// Rules: rules/compiler/parser_recovery.md §§7.2,21,73;
// rules/foundations/lexical_structure.md §§2–4,14.2.
func startsLaterSourceLine(previous, next lexer.Token) bool {
	line, _ := previous.EndPosition()
	return previous.File == next.File && next.Line > line
}

// sourceTokensTouch distinguishes attached expression suffixes and invalid
// call-like assertion spelling from ordinary whitespace-separated tokens.
// Rules: rules/foundations/grammar.md §§69.1,76(2),78(1);
// rules/errors/panic.md §15.1.
func sourceTokensTouch(previous, next lexer.Token) bool {
	line, column := previous.EndPosition()
	return previous.File == next.File && next.Line == line && next.Column == column
}

// peekStartsCallableDeclaration distinguishes a named callable declaration
// from a function type across whitespace. Recovery must not swallow a sibling
// declaration or reject a multiline `fn(...) Return` type as a new declaration.
// Rules: rules/foundations/grammar.md — FunctionDeclaration, FunctionType;
// rules/compiler/parser_recovery.md §§7.2,46.
func (p *Parser) peekStartsCallableDeclaration() bool {
	state := p.l.Snapshot()
	defer p.l.Restore(state)
	token := p.peekToken
	if token.Type == lexer.MUT || token.Type == lexer.CONSUME_ARROW {
		token = p.l.NextToken()
		for token.Type == lexer.COMMENT {
			token = p.l.NextToken()
		}
	}
	if token.Type != lexer.FN {
		return false
	}
	token = p.l.NextToken()
	for token.Type == lexer.COMMENT {
		token = p.l.NextToken()
	}
	return token.Type == lexer.IDENT
}
