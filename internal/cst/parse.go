package cst

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sort"
)

// ParsedDocument is the shared lossless syntax snapshot. Semantic analysis is
// never needed. Uncertain syntax protects the complete source conservatively;
// its detailed grammar/recovery/trivia records remain available to consumers.
// Rules: rules/tooling/formatter.md — §§5,25; rules/compiler/parser_recovery.md — Token and trivia retention.
type ParsedDocument struct {
	Document  Document
	Program   *ast.Program
	Parse     parser.ParseResult
	Malformed bool
}

// Parse projects one shared parser result onto the byte-lossless token tape.
// A failed projection or recovery never fabricates source or silently admits
// an uncertain region for formatting. Formatting valid neighbors is optional.
// Rules: rules/tooling/formatter.md — §5(1–6),§25(1–9).
func Parse(source, file string) ParsedDocument {
	p := parser.New(lexer.NewWithFile(source, file))
	p.EnableSyntaxRanges()
	parsed := p.Parse()
	document := Build(source, file)
	projected := document.ApplySyntax(p.SyntaxSnapshot(parsed.Program))
	document.ApplyProgramRoles(parsed.Program)
	document.applyLayoutRoles(parsed.Program)
	document.ApplyRecovery(parsed.Recovery)
	document.ParserDiagnostics = append([]parser.Diagnostic(nil), parsed.Diagnostics...)
	document.ApplyTrivia(parsed.Program.Comments)
	malformed := parsed.HasErrors || !projected || len(document.Diagnostics) > 0 || len(document.UnmatchedClosers) > 0
	for _, group := range document.Groups {
		malformed = malformed || group.Close < 0
	}
	for i := range document.Recovery {
		document.Recovery[i].Syntax = document.syntaxOwner(document.Recovery[i].Span)
		malformed = true
	}
	if malformed {
		document.Protected = document.protectUncertain(parsed.Program, parsed.Diagnostics)
	}
	return ParsedDocument{Document: document, Program: parsed.Program, Parse: parsed, Malformed: malformed}
}

// TriviaAttachment is a parser-established comment group with concrete lexical
// anchors. Missing anchors stay -1; comments never vanish when syntax is bad.
// Rules: rules/tooling/formatter.md — §§5,12,25.
type TriviaAttachment struct {
	Placement ast.CommentPlacement
	Anchor    int
	Syntax    int
	Elements  []int
}

// ApplyTrivia binds every real comment once and assigns all whitespace/comment
// elements to their containing grammatical node. Unattached trivia belongs to
// the compilation unit, not a guessed declaration. Source bytes never change.
// Rules: rules/tooling/formatter.md — §§5(2–5),12,25.
func (d *Document) ApplyTrivia(attachments []ast.CommentAttachment) {
	d.Trivia = nil
	d.TriviaOwners = make([]int, len(d.Elements))
	indexes := map[lexer.Token]int{}
	for i, e := range d.Elements {
		indexes[e.Token] = i
		d.TriviaOwners[i] = -1
	}
	seen := map[int]bool{}
	for _, attachment := range attachments {
		item := TriviaAttachment{Placement: attachment.Placement, Anchor: -1, Syntax: -1}
		if index, ok := indexes[attachment.Anchor]; ok {
			item.Anchor = index
			item.Syntax = d.syntaxOwner(d.Elements[index].Span)
		}
		for _, token := range attachment.Comments {
			if index, ok := indexes[token]; ok && d.Elements[index].Kind == Comment && !seen[index] {
				item.Elements = append(item.Elements, index)
				seen[index] = true
			}
		}
		if len(item.Elements) > 0 {
			d.Trivia = append(d.Trivia, item)
		}
	}
	for i, e := range d.Elements {
		if e.Kind == Whitespace || e.Kind == Comment {
			d.TriviaOwners[i] = d.syntaxOwner(e.Span)
		}
		if e.Kind == Comment && !seen[i] {
			d.Trivia = append(d.Trivia, TriviaAttachment{Placement: ast.CommentDetached, Anchor: -1, Syntax: d.TriviaOwners[i], Elements: []int{i}})
		}
	}
}

// syntaxOwner finds the deepest containing source envelope, using the existing
// hierarchy rather than reconstructing declarations or expressions from text.
// Rules: rules/tooling/formatter.md — §5.
func (d Document) syntaxOwner(span Span) int {
	index := sort.Search(len(d.Syntax), func(i int) bool { return d.Syntax[i].Span.Start > span.Start }) - 1
	for index >= 0 {
		if d.Syntax[index].Span.Start <= span.Start && d.Syntax[index].Span.End >= span.End {
			return index
		}
		index = d.Syntax[index].Parent
	}

	return -1
}

// protectUncertain preserves complete physical lines of uncertain top-level
// productions. Unlocated recovery, lexical damage or an uncovered diagnostic
// conservatively protects the entire file. A valid sibling is never used to
// infer the missing production's boundaries.
// Rules: rules/tooling/formatter.md — §25(1–7).
func (d Document) protectUncertain(program *ast.Program, diagnostics []parser.Diagnostic) []Span {
	text := d.Text()
	whole := []Span{{Start: 0, End: len(text)}}
	if len(d.Diagnostics) > 0 || len(d.UnmatchedClosers) > 0 {
		return whole
	}
	for _, g := range d.Groups {
		if g.Close < 0 {
			return whole
		}
	}
	for _, recovery := range d.Recovery {
		if !recovery.Located {
			return whole
		}
	}
	var spans []Span
	for _, stmt := range program.Statements {
		index, found := d.syntaxByAST[stmt]
		if !found {
			return whole
		}
		if d.Syntax[index].Complete {
			continue
		}
		span := d.Syntax[index].Span
		for span.Start > 0 && text[span.Start-1] != '\n' && text[span.Start-1] != '\r' {
			span.Start--
		}
		for span.End < len(text) && text[span.End] != '\n' && text[span.End] != '\r' {
			span.End++
		}
		if span.End < len(text) && text[span.End] == '\r' {
			span.End++
		}
		if span.End < len(text) && text[span.End] == '\n' {
			span.End++
		}
		spans = append(spans, span)
	}
	for _, diagnostic := range diagnostics {
		covered := false
		for _, span := range spans {
			covered = covered || diagnostic.Primary.ByteStart >= span.Start && diagnostic.Primary.ByteStart <= span.End
		}
		if !covered {
			return whole
		}
	}
	if len(spans) == 0 {
		return whole
	}
	return spans
}

// SafeStatementSpans exposes only complete source productions disjoint from
// every protected interval; callers cannot use recovery as a rewrite license.
// Rules: rules/tooling/formatter.md — §§25(5),26.
func (d Document) SafeStatementSpans(program *ast.Program) []Span {
	var spans []Span
	seen := map[Span]bool{}
	for _, stmt := range program.Statements {
		span, known := d.SyntaxSpan(stmt)
		if !known || seen[span] {
			continue
		}
		safe := true
		for _, protected := range d.Protected {
			if span.Start < protected.End && protected.Start < span.End {
				safe = false
				break
			}
		}
		if safe {
			spans = append(spans, span)
			seen[span] = true
		}
	}
	return spans
}
