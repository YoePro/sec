// Package cst provides a lossless lexical syntax layer for source-to-source
// tooling. Parser roles (ApplyProgramRoles) and parser recovery nodes
// (ApplyRecovery) are attached on top of this source-ordered foundation;
// parser-owned grammar envelopes are projected by ApplySyntax.
package cst

import (
	"sec/internal/ast"
	"sec/internal/parser"
	"strings"

	"sec/internal/lexer"
)

// Kind classifies a real source element. In particular, malformed lexer
// tokens remain error elements rather than disappearing from the syntax model.
type Kind string

const (
	Token      Kind = "token"
	Whitespace Kind = "whitespace"
	Comment    Kind = "comment"
	Error      Kind = "error"
	BOM        Kind = "bom"
)

// Span is a half-open byte range in the original UTF-8 source. The lexer token
// separately retains its one-based scalar line and column.
type Span struct {
	Start int
	End   int
}

// Element retains exact source bytes, even when the lexer diagnoses invalid
// UTF-8 and represents an offending byte as a replacement scalar internally.
type Element struct {
	Kind  Kind
	Span  Span
	Text  string
	Token lexer.Token
	Roles []Role
}

// Document is a lossless concrete source model. Elements are
// source-ordered, non-overlapping, and cover every source byte exactly once.
// Groups add delimiter nesting without assigning grammatical roles; unmatched
// closers remain source element indexes. EOF is kept separately because it is
// a zero-width lexical anchor. Recovery holds parser missing-token and
// skipped-token nodes once ApplyRecovery attaches them; they reference
// elements but never add source bytes. ExpressionContinuations connect
// parser-owned expression continuation lines with their grammatical keyword.
type Document struct {
	Trivia            []TriviaAttachment
	TriviaOwners      []int
	ParserDiagnostics []parser.Diagnostic
	Protected         []Span

	// Syntax is the parser-owned grammatical hierarchy above the token tape.
	// Rules: rules/tooling/formatter.md — §5.
	Syntax      []SyntaxNode
	syntaxByAST map[ast.Node]int

	Elements                []Element
	Groups                  []DelimiterGroup
	UnmatchedClosers        []int
	EOF                     lexer.Token
	Diagnostics             []lexer.Diagnostic
	Recovery                []RecoveryNode
	ExpressionContinuations []ExpressionContinuation

	// continuationAnchors and bindingExtents are the parser-owned, index-based
	// inputs of the line-dependent facts that applyLineFacts derives.
	continuationAnchors []elementExtent
	bindingExtents      []elementExtent

	// origins holds, for a snapshot carried forward by Rebase, each element's
	// start offset in the source the AST was parsed from (-1 for whitespace
	// that source did not have); nil means the AST was parsed from this text.
	origins []int
}

// ASTStart returns the offset that AST tokens use for element index: its
// start in the source the AST was parsed from.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2).
func (d Document) ASTStart(index int) int {
	if d.origins != nil {
		return d.origins[index]
	}
	return d.Elements[index].Span.Start
}

// ASTIndexes maps the AST offset of every token and comment (lexer.Token
// ByteStart) to its element index, also for a carried-forward snapshot.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2).
func (d Document) ASTIndexes() map[int]int {
	indexes := make(map[int]int, len(d.Elements))
	for index, element := range d.Elements {
		if element.Kind != Whitespace && d.ASTStart(index) >= 0 {
			indexes[d.ASTStart(index)] = index
		}
	}
	return indexes
}

// Text reconstitutes the exact source, including comments, invalid bytes,
// whitespace, physical line endings, and an optional initial BOM. Virtual
// missing tokens are never printed.
func (d Document) Text() string {
	var result strings.Builder
	for _, element := range d.Elements {
		result.WriteString(element.Text)
	}
	return result.String()
}

// Build consumes the same lexer used by the AST parser, fills the gaps between
// its real tokens with source-preserving whitespace trivia, and derives a
// non-synthetic delimiter hierarchy from the resulting token tape.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §§1.1, 3, 5, 18, 20
//   - rules/tooling/formatter.md — "Source model", Appendix A.5
//   - rules/compiler/parser_recovery.md — "Token and trivia retention"
func Build(source, file string) Document {
	lex := lexer.NewWithFile(source, file)
	document := Document{}
	previousEnd := 0
	if strings.HasPrefix(source, "\xef\xbb\xbf") {
		document.Elements = append(document.Elements, Element{Kind: BOM, Span: Span{0, 3}, Text: source[:3]})
		previousEnd = 3
	}
	for {
		token := lex.NextToken()
		if token.Type == lexer.EOF {
			document.EOF = token
			if previousEnd < len(source) {
				document.appendTrivia(source, previousEnd, len(source))
			}
			break
		}
		start := token.ByteStart
		end := token.ByteEnd
		if previousEnd < start {
			document.appendTrivia(source, previousEnd, start)
		}
		kind := Token
		switch token.Type {
		case lexer.COMMENT:
			kind = Comment
		case lexer.ILLEGAL:
			kind = Error
		}
		document.Elements = append(document.Elements, Element{
			Kind: kind, Span: Span{start, end}, Text: source[start:end], Token: token,
		})
		previousEnd = end
	}
	document.Diagnostics = lex.Diagnostics()
	document.buildDelimiterGroups(len(source))
	return document
}

// appendTrivia keeps lexer-skipped whitespace while retaining a later BOM as
// an error element: the lexer decodes that invalid scalar to a space for
// recovery, but its original bytes must not be mislabeled as whitespace.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §1.1 "Encoding"
//   - rules/tooling/formatter.md — "Source model"
func (d *Document) appendTrivia(source string, start, end int) {
	const bom = "\xef\xbb\xbf"
	for start < end {
		index := strings.Index(source[start:end], bom)
		if index < 0 {
			d.Elements = append(d.Elements, Element{Kind: Whitespace, Span: Span{start, end}, Text: source[start:end]})
			return
		}
		at := start + index
		if at > start {
			d.Elements = append(d.Elements, Element{Kind: Whitespace, Span: Span{start, at}, Text: source[start:at]})
		}
		d.Elements = append(d.Elements, Element{Kind: Error, Span: Span{at, at + len(bom)}, Text: source[at : at+len(bom)]})
		start = at + len(bom)
	}
}
