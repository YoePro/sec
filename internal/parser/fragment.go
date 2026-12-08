package parser

import (
	"sort"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// FragmentContext is what a whole-file parse knows when it reaches a
// top-level item: the item's place in the file.
type FragmentContext struct {
	// Previous is the last token of the preceding top-level item; the
	// fragment starts right after it. A zero token starts at the file start.
	Previous lexer.Token
	// HasStatements reports that a statement precedes the item, so a
	// `#target` directive is misplaced.
	HasStatements bool
	// AtFileStart reports that no source-bearing statement precedes the
	// item, so a leading `@target` selects the whole file.
	AtFileStart bool
	// FileTarget is the file's target directive or file-level `@target`
	// from the preceding items, against which statement selectors are
	// checked.
	FileTarget *ast.TargetDirective
}

// Fragment is one top-level item parsed on its own: everything after the
// previous item up to and including the item's last token.
type Fragment struct {
	// Start and End are the item's byte range: Start is the end of
	// FragmentContext.Previous, End the end of its last token.
	Start, End int
	// Statements holds the item's statement, or each declaration of an
	// import group; it is empty for comments that end the file.
	Statements    []ast.Statement
	Documentation []ast.DocumentationAttachment
	// Comments attaches every comment in the range, anchored as a whole-file
	// parse anchors it (a trailing comment of the previous item anchors to
	// FragmentContext.Previous).
	Comments []ast.CommentAttachment
	// Syntax holds the concrete envelope of every node of Statements.
	Syntax []SyntaxRange
	// Tokens are the real tokens and comments of the range in source order.
	Tokens      []lexer.Token
	Diagnostics []Diagnostic
	Warnings    []string
	Recovery    []RecoveryEvent
	HasErrors   bool
	// FileTarget is the file target after the item, for the next one.
	FileTarget *ast.TargetDirective
}

// ParseTopLevelFragment parses the top-level item that follows
// context.Previous in source exactly as a whole-file parse of source parses
// it, with the same positions: the lexer reads the whole source, so the
// item's lookahead sees the same following tokens, and only the item's own
// tokens, comments and nodes are returned. It reports false when Previous
// does not end at a scalar boundary of source.
//
// Rules:
//   - rules/tooling/formatter.md — § 5(1)–(5)
//   - rules/foundations/grammar.md — CompilationUnit
//   - rules/foundations/lexical_structure.md — §§5.4–5.5
func ParseTopLevelFragment(source, file string, context FragmentContext) (Fragment, bool) {
	l := lexer.NewWithFile(source, file)
	start := 0
	if context.Previous.Type != "" {
		start = context.Previous.ByteEnd
		line, column := context.Previous.EndPosition()
		if !l.Seek(start, line, column) {
			return Fragment{}, false
		}
	}
	p := New(l)
	p.EnableSyntaxRanges()
	p.fileTarget = context.FileTarget
	program := &ast.Program{}
	p.documentation = nil
	more := p.parseTopLevelItem(program, context.HasStatements, context.AtFileStart)

	next := p.curToken
	fragment := Fragment{Start: start, End: start, Statements: program.Statements, FileTarget: p.fileTarget}
	for _, token := range p.sourceTokens {
		if token.Type == lexer.EOF || token.ByteStart < start || token.ByteStart >= next.ByteStart {
			continue
		}
		fragment.Tokens = append(fragment.Tokens, token)
		fragment.End = max(fragment.End, token.ByteEnd)
	}
	if !more {
		// Comments that end the file: the region runs to EOF.
		fragment.Tokens = nil
		for _, token := range p.sourceTokens {
			if token.Type != lexer.EOF && token.ByteStart >= start {
				fragment.Tokens = append(fragment.Tokens, token)
				fragment.End = max(fragment.End, token.ByteEnd)
			}
		}
	}
	sort.SliceStable(fragment.Tokens, func(i, j int) bool { return fragment.Tokens[i].ByteStart < fragment.Tokens[j].ByteStart })

	anchors := append([]lexer.Token(nil), fragment.Tokens...)
	if context.Previous.Type != "" {
		anchors = append([]lexer.Token{context.Previous}, anchors...)
	}
	if !more {
		// Comments that end the file are followed by EOF, as in the whole
		// file; inside an item every comment is followed by an item token.
		for _, token := range p.sourceTokens {
			if token.Type == lexer.EOF {
				anchors = append(anchors, token)
				break
			}
		}
	}
	comments := buildCommentAttachments(anchors, program)
	for _, attachment := range comments {
		if len(attachment.Comments) > 0 && attachment.Comments[0].ByteStart >= start {
			fragment.Comments = append(fragment.Comments, attachment)
		}
	}
	sort.SliceStable(p.documentation, func(left, right int) bool {
		return p.documentation[left].Comments[0].ByteStart < p.documentation[right].Comments[0].ByteStart
	})
	fragment.Documentation = append([]ast.DocumentationAttachment(nil), p.documentation...)
	if ranges := p.SyntaxRanges(program); len(ranges) > 0 {
		fragment.Syntax = ranges[1:] // ranges[0] is the program's own envelope
	}
	fragment.Diagnostics = p.Diagnostics()
	fragment.Warnings = append([]string(nil), p.warnings...)
	fragment.Recovery = p.RecoveryEvents()
	fragment.HasErrors = len(p.errors) > 0
	return fragment, true
}
