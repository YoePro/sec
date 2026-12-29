package parser

import (
	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// externDeclaresType reports whether the current `extern "ABI"` is followed by
// `type` instead of `fn`, without consuming anything.
// Rules: rules/foundations/grammar.md — "Foreign declarations"; rules/platform/ffi.md — § 51.
func (p *Parser) externDeclaresType() bool {
	return p.peekToken.Type == lexer.STRING && p.tokenAfterPeek() == lexer.TYPE
}

// parseForeignTypeDeclaration parses `extern "C" type Name struct` with or
// without a body, `extern "C" type Name union` and `extern "C" type Name enum`.
// The header and body are those of an ordinary type declaration, so recovery
// inside them is shared.
//
// Recovery audit: a failed type declaration propagates to the enclosing
// declaration owner; an unsupported form keeps its parsed declaration only
// when that declaration is a struct, a union or an enum.
//
// Rules:
//   - rules/foundations/grammar.md — ForeignTypeDeclaration
//   - rules/platform/ffi.md — §§ 15, 17–19, 48, 51
//   - rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46
func (p *Parser) parseForeignTypeDeclaration() ast.Statement {
	externToken := p.curToken
	p.nextToken()
	abiToken := p.curToken
	abi := trimStringQuotes(abiToken.Lexeme)
	if abi != "C" {
		p.addDiagnostic(compilerdiagnostics.ParserUnsupportedForeignForm, abiToken, nil, &abiToken,
			"a foreign type declaration uses the C representation; write extern \"C\" type at %d:%d", abiToken.Line, abiToken.Column)
	}
	p.nextToken()

	p.foreignStructHeader = true
	parsed := p.parseTypeDeclStatement()
	p.foreignStructHeader = false

	if enum, ok := parsed.(*ast.EnumDeclaration); ok && enum != nil {
		p.checkForeignEnumHeader(enum)
		enum.Token, enum.ForeignABI = externToken, abi
		return enum
	}
	declaration, ok := parsed.(*ast.TypeDeclStatement)
	if !ok || declaration == nil || declaration.StructType == nil {
		if parsed != nil && (!ok || declaration != nil) {
			p.addDiagnostic(compilerdiagnostics.ParserUnsupportedForeignForm, externToken, nil, nil,
				"only a struct, a union or an enum can be declared extern \"C\" type at %d:%d", externToken.Line, externToken.Column)
		}
		return nil
	}
	p.rejectForeignTypeParameters(declaration.GenericParameters)
	declaration.Token = externToken
	declaration.ForeignABI = abi
	return declaration
}

// parseForeignUnionType parses the members of a C union, which are written like
// the fields of a struct. The current token is `union`.
//
// Recovery audit: a missing body returns nil and the caller drops the
// declaration; a present body keeps every member it could read.
//
// Rules:
//   - rules/foundations/grammar.md — ForeignUnionBody
//   - rules/platform/ffi.md — § 18
//   - rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46
func (p *Parser) parseForeignUnionType() *ast.StructType {
	defer p.withRecoveryContext(RecoveryContextStruct)()
	p.foreignStructHeader = false
	union := &ast.StructType{Token: p.curToken, Overlapping: true}
	if p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == contextualError {
		p.nextToken()
		p.addDiagnostic(compilerdiagnostics.ParserUnsupportedForeignForm, p.curToken, nil, nil,
			"a C union is not a Sec error type at %d:%d", p.curToken.Line, p.curToken.Column)
	}
	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	open := p.curToken
	union.Fields = p.parseStructFields()
	p.closeDeclarationBody(open, "union")
	return union
}

// rejectForeignTypeParameters refuses type parameters on a C type.
// Rules: rules/platform/ffi.md — §§ 15, 48.
func (p *Parser) rejectForeignTypeParameters(parameters []*ast.GenericParameter) {
	if len(parameters) == 0 || parameters[0] == nil || parameters[0].Name == nil {
		return
	}
	token := parameters[0].Name.Token
	p.addDiagnostic(compilerdiagnostics.ParserUnsupportedForeignForm, token, nil, nil,
		"a C type has no type parameters at %d:%d", token.Line, token.Column)
}

// checkForeignEnumHeader refuses what an ordinary enum header may say and a C
// enum decides itself: its representation, and that it is an error type.
// Rules: rules/platform/ffi.md — § 19; rules/foundations/grammar.md — ForeignTypeDeclaration.
func (p *Parser) checkForeignEnumHeader(enum *ast.EnumDeclaration) {
	p.rejectForeignTypeParameters(enum.GenericParameters)
	token := enum.Token
	if enum.Name != nil {
		token = enum.Name.Token
	}
	if enum.UnderlyingType != nil || enum.BitUnderlying {
		p.addDiagnostic(compilerdiagnostics.ParserUnsupportedForeignForm, token, nil, nil,
			"the C ABI of the target selects the representation of a C enum; remove the underlying type at %d:%d", token.Line, token.Column)
	}
	if enum.ErrorType {
		p.addDiagnostic(compilerdiagnostics.ParserUnsupportedForeignForm, enum.ErrorToken, nil, nil,
			"a C enum is not a Sec error type at %d:%d", enum.ErrorToken.Line, enum.ErrorToken.Column)
	}
}
