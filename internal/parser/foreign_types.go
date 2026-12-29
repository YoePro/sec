package parser

import (
	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// foreignFunctionForm is the word after `c::` in a C function-pointer type.
const foreignFunctionForm = "fn"

// foreignQualifiedName is one parsed c:: qualified name. The lexer produces
// `::` as one DOUBLE_COLON token; the parser accepts it as a qualification
// separator only when it touches the names on both sides, so `c :: int` is
// rejected rather than silently joined.
type foreignQualifiedName struct {
	Name       string
	Token      lexer.Token
	Separators []lexer.Token
	Valid      bool
	// Form is `fn`, `callback` or `flex` for the foreign form of that name,
	// whose own syntax follows the current token; it is empty for a name.
	Form string
}

// atForeignQualifier reports whether the current token starts a c::
// foreign qualification, or the removed C:: spelling that is diagnosed and
// recovered as c::.
//
// Rules:
//   - rules/foundations/grammar.md — ForeignTypeReference
//   - rules/platform/ffi.md — §5 "Fundamental C ABI scalar family"; §6 "C library and platform binding namespaces"
//   - rules/corrections/applied/md020-md021-md023-md024-ffi-c-bindings-null-correction-20261008.md — §2
func (p *Parser) atForeignQualifier() bool {
	if p.curToken.Type != lexer.IDENT || (p.curToken.Lexeme != "C" && p.curToken.Lexeme != "c") {
		return false
	}
	return p.peekToken.Type == lexer.DOUBLE_COLON
}

// parseForeignQualifiedName consumes `c::segment{::segment}`. One segment
// names a compiler-known fundamental C type, more segments a binding of the
// selected platform C environment; Sema distinguishes them. c::fn, c::callback
// and c::flex are returned as forms. The removed C:: prefix and whitespace
// around `::` are diagnosed (MD-020 §2.1, §2.4).
//
// Rules:
//   - rules/foundations/grammar.md — ForeignTypeReference
//   - rules/platform/ffi.md — §5, §6, §24, §22, §25, §51 "Parser requirements"
//   - rules/corrections/applied/md020-md021-md023-md024-ffi-c-bindings-null-correction-20261008.md — §2.1–2.4, §2.8
func (p *Parser) parseForeignQualifiedName() foreignQualifiedName {
	family := p.curToken
	result := foreignQualifiedName{Name: "c", Token: family}
	valid := true
	if family.Lexeme == "C" {
		p.addDiagnostic(compilerdiagnostics.ParserRemovedUppercaseForeignQualifier, family, nil, &family,
			"the C:: qualification was removed; write c:: instead")
		valid = false
	}
	segments := 0
	last := family
	for p.peekToken.Type == lexer.DOUBLE_COLON {
		p.nextToken()
		separator := p.curToken
		result.Separators = append(result.Separators, separator)
		if separator.ByteStart != last.ByteEnd || p.peekToken.ByteStart != separator.ByteEnd {
			p.addDiagnostic(compilerdiagnostics.ParserMalformedForeignQualification, separator, nil, &separator,
				"a c:: qualification contains no whitespace inside or around ::")
			valid = false
		}
		if segments == 0 && (p.peekToken.Type == lexer.FN || p.peekToken.Lexeme == contextualCallback || p.peekToken.Lexeme == contextualFlex) {
			p.nextToken()
			result.Form = p.curToken.Lexeme
			result.Name += "::" + result.Form
			p.extendForeignToken(&result)
			result.Valid = valid
			return result
		}
		if p.peekToken.Type != lexer.IDENT {
			p.addDiagnostic(compilerdiagnostics.ParserMalformedForeignQualification, separator, []lexer.TokenType{lexer.IDENT}, &p.peekToken,
				"expected a name immediately after %s::", result.Name)
			p.extendForeignToken(&result)
			return result
		}
		p.nextToken()
		last = p.curToken
		result.Name += "::" + p.curToken.Lexeme
		segments++
	}
	p.extendForeignToken(&result)
	result.Valid = valid && segments > 0
	return result
}

// extendForeignToken makes the name token span the complete qualification so
// diagnostics, hover, and definitions cover the whole foreign name.
func (p *Parser) extendForeignToken(name *foreignQualifiedName) {
	name.Token.Lexeme = name.Name
	name.Token.EndLine = p.curToken.EndLine
	name.Token.EndColumn = p.curToken.EndColumn
	name.Token.ByteEnd = p.curToken.ByteEnd
}

// parseForeignFunctionTypeReference parses the signature of a C
// function-pointer type after `c::fn`. Unlike a native function type it has no
// callable capability, parameter modes or execution requirements, and its
// bare final `...` is the C variadic marker.
//
// Rules:
//   - rules/platform/ffi.md — §24 "C function-pointer types"; §26; §51
//   - rules/foundations/grammar.md — ForeignTypeReference
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes"
func (p *Parser) parseForeignFunctionTypeReference(foreign foreignQualifiedName) *ast.TypeReference {
	ref := &ast.TypeReference{Token: foreign.Token, Name: foreign.Name, ForeignSeparators: foreign.Separators, ForeignFunction: true}
	if !p.expectPeek(lexer.LPAREN) {
		return p.markInvalidTypeReference(ref)
	}
	invalid := !foreign.Valid
	for p.peekToken.Type != lexer.RPAREN && p.peekToken.Type != lexer.EOF {
		if p.peekToken.Type == lexer.SPREAD {
			ref.CVariadic = p.parseCVariadicMarker()
			if ref.CVariadic == nil {
				return p.markInvalidTypeReference(ref)
			}
			break
		}
		if !p.expectPeekTypeStart() {
			return p.markInvalidTypeReference(ref)
		}
		parameter := p.parseTypeReference()
		ref.FunctionParameterTypes = append(ref.FunctionParameterTypes, parameter)
		invalid = invalid || parameter == nil || parameter.Invalid
		if p.peekToken.Type != lexer.COMMA {
			break
		}
		p.nextToken()
	}
	if p.curToken.Type != lexer.RPAREN || ref.CVariadic == nil {
		if !p.expectPeek(lexer.RPAREN) {
			return p.markInvalidTypeReference(ref)
		}
	}
	if !p.expectPeekTypeStart() {
		return p.markInvalidTypeReference(ref)
	}
	ref.FunctionReturnType = p.parseTypeReference()
	if invalid || ref.FunctionReturnType == nil || ref.FunctionReturnType.Invalid {
		return p.markInvalidTypeReference(ref)
	}
	return ref
}

// parseForeignFlexibleTypeReference parses the element type of a C
// flexible-array member after `c::flex`. Sema decides where it may stand.
//
// Rules:
//   - rules/platform/ffi.md — §22 "C flexible-array members"; §51
//   - rules/foundations/grammar.md — ForeignTypeReference
func (p *Parser) parseForeignFlexibleTypeReference(foreign foreignQualifiedName) *ast.TypeReference {
	ref := &ast.TypeReference{Token: foreign.Token, Name: foreign.Name, ForeignSeparators: foreign.Separators, ForeignFlexible: true}
	if !p.expectPeek(lexer.LBRACKET) {
		return p.markInvalidTypeReference(ref)
	}
	ref.TypeArgumentOpen = p.curToken
	if !p.expectPeekTypeStart() {
		return p.markInvalidTypeReference(ref)
	}
	element := p.parseTypeReference()
	ref.TypeArgs = []*ast.TypeReference{element}
	if !p.expectPeek(lexer.RBRACKET) {
		return p.markInvalidTypeReference(ref)
	}
	ref.TypeArgumentClose = p.curToken
	if !foreign.Valid || element == nil || element.Invalid {
		return p.markInvalidTypeReference(ref)
	}
	return ref
}
