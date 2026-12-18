package parser

import (
	"reflect"
	"sort"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
)

// SyntaxRange is source provenance from a grammar production, not another AST.
// Bounds include the production's actual delimiters, even when grouping is
// erased from the semantic AST. Node is only an association with that parse.
// Rules: rules/tooling/formatter.md — §5(2–5),§25.
type SyntaxRange struct {
	Node       ast.Node
	Start, End int
	Complete   bool
}

// EnableSyntaxRanges opts source tooling into concrete production envelopes.
// Ordinary compiler parsing avoids this additional metadata allocation.
// Call before ParseProgram; enabling again starts a fresh collection.
// Rules: rules/tooling/formatter.md — §5(4–6).
func (p *Parser) EnableSyntaxRanges() { p.syntaxRanges = map[ast.Node]SyntaxRange{} }

// SyntaxRanges returns detached records only for nodes in the returned source
// AST. Discarded speculative parses cannot leak into the syntax snapshot.
// Source traversal is shared with the compiler, without semantic re-resolution.
// Rules: rules/tooling/formatter.md — §5(4–6); rules/compiler/parser_recovery.md — recovery structure.
func (p *Parser) SyntaxRanges(program *ast.Program) []SyntaxRange {
	if p.syntaxRanges == nil || program == nil {
		return nil
	}
	end := 0
	for _, token := range p.sourceTokens {
		if token.Type == lexer.EOF && token.ByteStart > end {
			end = token.ByteStart
		}
	}
	if end == 0 {
		for _, token := range p.sourceTokens {
			end = max(end, token.ByteEnd)
		}
	}
	ranges := []SyntaxRange{{Node: program, Start: 0, End: end, Complete: len(p.errors) == 0}}
	_ = walk.Inspect(program, func(value any) error {
		if node, ok := value.(ast.Node); ok {
			if source, found := p.syntaxRanges[node]; found {
				ranges = append(ranges, source)
			}
		}
		return nil
	})
	return ranges
}

// recordSyntaxRange retains exact consumed endpoints and conservative validity.
// Re-entering the same node (attributes or grouping) expands its envelope rather
// than generating a second grammatical interpretation. Real parser diagnostics
// make that production uncertain; no missing token becomes a real byte.
// Rules: rules/tooling/formatter.md — §§5,25; rules/compiler/parser_recovery.md — Virtual missing tokens.
func (p *Parser) recordSyntaxRange(node ast.Node, start, end lexer.Token, diagnostics int) {
	if p.syntaxRanges == nil || node == nil || reflect.ValueOf(node).IsNil() || start.Type == "" || start.ByteStart < 0 || end.ByteEnd < start.ByteStart {
		return
	}
	complete := len(p.diagnostics) == diagnostics
	switch value := node.(type) {
	case *ast.InvalidStatement, *ast.InvalidDeclaration, *ast.InvalidExpression:
		complete = false
	case *ast.TypeReference:
		complete = complete && !value.Invalid
	}
	source := SyntaxRange{Node: node, Start: start.ByteStart, End: end.ByteEnd, Complete: complete}
	if previous, ok := p.syntaxRanges[node]; ok {
		source.Start = min(source.Start, previous.Start)
		source.End = max(source.End, previous.End)
		source.Complete = source.Complete && previous.Complete
	}
	p.syntaxRanges[node] = source
}

// parseStatement records the grammar dispatch's concrete source envelope.
// Rules: rules/foundations/grammar.md — Statements; rules/tooling/formatter.md — §5.
func (p *Parser) parseStatement() ast.Statement {
	start, diagnostics := p.curToken, len(p.diagnostics)
	node := p.parseStatementCore()
	// Declarations keep independent header/member/body recovery boundaries.
	// An executable statement is atomic, even if a delimiter was virtual.
	// Rules: rules/compiler/parser_recovery.md §§14,76.2–76.4.
	switch node.(type) {
	case *ast.FunctionDeclaration, *ast.TypeDeclStatement, *ast.UnitDeclStatement,
		*ast.EnumDeclaration, *ast.InterfaceDeclaration, *ast.ImplStatement:
	default:
		p.recordRecoveredSyntax(node, diagnostics)
	}
	p.recordSyntaxRange(node, start, p.curToken, diagnostics)
	return node
}

// parseExpression records grouping and real operator/call delimiters without
// reinterpreting precedence or copying semantic expression fields.
// Rules: rules/foundations/grammar.md — Expressions; rules/tooling/formatter.md — §5.
// Recovery audit: This is the committed expression boundary: an internal nil failure
// becomes InvalidExpression with its primary diagnostic and consumed source,
// rather than leaking an absent child to a binding, return or argument list.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,31–32,37,63–66.
func (p *Parser) parseExpression(level precedence) ast.Expression {
	start, diagnostics := p.curToken, len(p.diagnostics)
	node := p.parseExpressionCore(level)
	if node == nil {
		node = p.retainFailedExpression(start, diagnostics)
	}
	p.recordRecoveredSyntax(node, diagnostics)
	p.recordSyntaxRange(node, start, p.curToken, diagnostics)
	return node
}

// parseTypeReference records the original type spelling including real suffixes.
// Rules: rules/foundations/grammar.md — TypeReference; rules/tooling/formatter.md — §5.
func (p *Parser) parseTypeReference() *ast.TypeReference {
	start, diagnostics := p.curToken, len(p.diagnostics)
	node := p.parseTypeReferenceCore()
	p.recordRecoveredSyntax(node, diagnostics)
	p.recordSyntaxRange(node, start, p.curToken, diagnostics)
	return node
}

// recordRecoveredSyntax preserves a diagnosed production's exact AST identity
// even when recovery kept its ordinary shape (for example a call missing ')').
// This is always enabled, independently of optional formatter syntax ranges.
// Rules: rules/compiler/parser_recovery.md §§11,14–15,76.2–76.4.
func (p *Parser) recordRecoveredSyntax(node ast.Node, diagnostics int) {
	if node != nil && !reflect.ValueOf(node).IsNil() && len(p.diagnostics) > diagnostics {
		p.recoveredSyntax = append(p.recoveredSyntax, node)
	}
}

// parseStatementBlock records the complete block including its closing brace.
// Rules: rules/foundations/grammar.md — Blocks; rules/tooling/formatter.md — §5.
func (p *Parser) parseStatementBlock(name string) *ast.BlockStatement {
	start, diagnostics := p.curToken, len(p.diagnostics)
	node := p.parseStatementBlockCore(name)
	p.recordSyntaxRange(node, start, p.curToken, diagnostics)
	return node
}

// parseFunctionDeclaration also records members parsed directly inside impls.
// Rules: rules/foundations/grammar.md — FunctionDeclaration; rules/tooling/formatter.md — §5.
func (p *Parser) parseFunctionDeclaration() *ast.FunctionDeclaration {
	start, diagnostics := p.curToken, len(p.diagnostics)
	node := p.parseFunctionDeclarationCore()
	p.recordSyntaxRange(node, start, p.curToken, diagnostics)
	return node
}

// SyntaxSnapshot binds grammar envelopes to the exact source-token tape.
// Trivia gaps remain owned by the lossless CST, not reconstructed from AST.
// Rules: rules/tooling/formatter.md — §5(2–5).
type SyntaxSnapshot struct {
	Ranges []SyntaxRange
	Tokens []lexer.Token
}

// SyntaxSnapshot exports a detached source parse, including real comments and
// EOF, so another document cannot accidentally accept these grammar ranges.
// Rules: rules/tooling/formatter.md — §§5,25.
func (p *Parser) SyntaxSnapshot(program *ast.Program) SyntaxSnapshot {
	if p.syntaxRanges == nil {
		return SyntaxSnapshot{}
	}
	tokens := append([]lexer.Token(nil), p.sourceTokens...)
	sort.SliceStable(tokens, func(i, j int) bool { return tokens[i].ByteStart < tokens[j].ByteStart })
	return SyntaxSnapshot{Ranges: p.SyntaxRanges(program), Tokens: tokens}
}
