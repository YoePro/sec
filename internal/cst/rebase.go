package cst

import (
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Rebase carries a valid parse forward to source that differs from the parsed
// source only in whitespace, comment text or trailing commas: the new
// source is lexed again, and when its tokens, comments and other
// non-whitespace elements are the same in the same order (same kinds and
// token types, the same token text, and comments of the same class), apart
// from commas inserted or removed before a list's closing delimiter, the parser-owned
// syntax hierarchy, roles, delimiter groups and trivia attachments are reused
// with the new lexical positions; a trailing comment after an inserted comma
// anchors to it, as the parser anchors it. Whitespace may change, appear between adjacent elements,
// or disappear; element indexes are remapped, whitespace ownership is derived
// from the syntax spans again, and the line-dependent facts (multiline
// bindings, expression continuations) are derived again from their recorded
// extents. A malformed parse, recovery, protected regions, or any structure
// that would refer to removed whitespace returns false, and the caller parses
// the new source.
//
// The AST in the result keeps the positions of the source it was parsed
// from; Document.ASTIndexes and Document.ASTStart translate them to elements,
// and a consumer that reads AST positions any other way must parse instead.
//
// Rules:
//   - rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2), § 29(1)
func (p ParsedDocument) Rebase(source string) (ParsedDocument, bool) {
	rebased, _, ok := p.rebaseLexed(Build(source, p.Document.EOF.File))
	return rebased, ok
}

// rebaseLexed is Rebase against lexed, a Build of the new source that it
// takes over. It also returns, for every old element index, the new element
// index (-1 for whitespace with no counterpart).
func (p ParsedDocument) rebaseLexed(lexed Document) (ParsedDocument, []int, bool) {
	old := p.Document
	if p.Malformed || p.Parse.HasErrors || p.Program == nil || len(old.Recovery) > 0 || len(old.Protected) > 0 || len(old.UnmatchedClosers) > 0 {
		return ParsedDocument{}, nil, false
	}
	if len(lexed.Diagnostics) > 0 || len(lexed.UnmatchedClosers) > 0 {
		return ParsedDocument{}, nil, false
	}
	index, inserted, ok := rebaseIndexes(old, lexed.Elements)
	if !ok {
		return ParsedDocument{}, nil, false
	}
	at := func(i int) (int, bool) {
		switch {
		case i < 0:
			return i, true
		case i >= len(index):
			return len(lexed.Elements), true
		}
		return index[i], index[i] >= 0
	}
	starts := make(map[int]int, len(old.Elements)+1)
	ends := make(map[int]int, len(old.Elements)+1)
	elements := lexed.Elements
	for i, element := range old.Elements {
		if index[i] < 0 {
			continue
		}
		next := elements[index[i]]
		starts[element.Span.Start] = next.Span.Start
		ends[element.Span.End] = next.Span.End
		elements[index[i]].Roles = element.Roles
	}
	// EOF anchors only an offset no element boundary already maps.
	if _, ok := starts[old.EOF.ByteStart]; !ok {
		starts[old.EOF.ByteStart] = lexed.EOF.ByteStart
	}
	if _, ok := ends[old.EOF.ByteStart]; !ok {
		ends[old.EOF.ByteStart] = lexed.EOF.ByteStart
	}
	mapSpan := func(span Span) (Span, bool) {
		start, startOK := starts[span.Start]
		end, endOK := ends[span.End]
		if span.Start == span.End {
			end, endOK = start, startOK
		}
		return Span{start, end}, startOK && endOK
	}
	document := old
	document.Elements = elements
	document.EOF = lexed.EOF
	document.Groups = append([]DelimiterGroup(nil), old.Groups...)
	for i := range document.Groups {
		group := &document.Groups[i]
		var spanOK, openOK, closeOK bool
		group.Span, spanOK = mapSpan(group.Span)
		group.Open, openOK = at(group.Open)
		group.Close, closeOK = at(group.Close)
		if !spanOK || !openOK || !closeOK {
			return ParsedDocument{}, nil, false
		}
	}
	document.Syntax = append([]SyntaxNode(nil), old.Syntax...)
	for i := range document.Syntax {
		node := &document.Syntax[i]
		var spanOK bool
		// The compilation unit ends at EOF, not at the final token.
		atEOF := node.Parent < 0 && node.Span.End == old.EOF.ByteStart
		if node.Span, spanOK = mapSpan(node.Span); !spanOK {
			return ParsedDocument{}, nil, false
		}
		if atEOF {
			node.Span.End = lexed.EOF.ByteStart
		}
		// As in ApplySyntax, a node's tape range follows from its envelope.
		node.First, node.Last = -1, -1
		first := sort.Search(len(elements), func(i int) bool { return elements[i].Span.End > node.Span.Start })
		last := sort.Search(len(elements), func(i int) bool { return elements[i].Span.Start >= node.Span.End }) - 1
		if first <= last && first < len(elements) {
			node.First, node.Last = first, last
		}
	}
	document.Trivia = append([]TriviaAttachment(nil), old.Trivia...)
	for i, attachment := range old.Trivia {
		var anchorOK bool
		attachment.Anchor, anchorOK = at(attachment.Anchor)
		members := make([]int, len(attachment.Elements))
		for j, member := range attachment.Elements {
			var memberOK bool
			if members[j], memberOK = at(member); !memberOK {
				return ParsedDocument{}, nil, false
			}
		}
		if !anchorOK {
			return ParsedDocument{}, nil, false
		}
		attachment.Elements = members
		document.Trivia[i] = attachment
	}
	remapExtents := func(extents []elementExtent) ([]elementExtent, bool) {
		result := make([]elementExtent, len(extents))
		for i, extent := range extents {
			var anchorOK, lastOK bool
			extent.Anchor, anchorOK = at(extent.Anchor)
			extent.Last, lastOK = at(extent.Last)
			if !anchorOK || !lastOK {
				return nil, false
			}
			result[i] = extent
		}
		return result, true
	}
	if document.continuationAnchors, ok = remapExtents(old.continuationAnchors); !ok {
		return ParsedDocument{}, nil, false
	}
	if document.bindingExtents, ok = remapExtents(old.bindingExtents); !ok {
		return ParsedDocument{}, nil, false
	}
	// A trailing comment anchors to the last token before it, which an
	// inserted trailing comma now is.
	for i := range document.Trivia {
		attachment := &document.Trivia[i]
		if attachment.Placement != ast.CommentTrailing || attachment.Anchor < 0 || len(attachment.Elements) == 0 {
			continue
		}
		for candidate := attachment.Elements[0] - 1; candidate > attachment.Anchor; candidate-- {
			if inserted[candidate] {
				attachment.Anchor = candidate
				attachment.Syntax = document.syntaxOwner(elements[candidate].Span)
				break
			}
		}
	}
	document.TriviaOwners = make([]int, len(elements))
	for i, element := range elements {
		document.TriviaOwners[i] = -1
		if element.Kind == Whitespace || element.Kind == Comment {
			document.TriviaOwners[i] = document.syntaxOwner(element.Span)
		}
	}
	document.origins = make([]int, len(elements))
	for i := range document.origins {
		document.origins[i] = -1
	}
	for i, element := range old.Elements {
		if index[i] >= 0 && element.Kind != Whitespace {
			document.origins[index[i]] = old.ASTStart(i)
		}
	}
	document.applyLineFacts()
	p.Document = document
	return p, index, true
}

// rebaseIndexes maps every old element index to its new index: non-whitespace
// elements pair in order and must agree in kind, token type and text; old
// whitespace maps to the new whitespace between the same neighbors, or -1
// when that gap no longer holds whitespace. inserted marks the new trailing
// commas.
func rebaseIndexes(document Document, next []Element) ([]int, []bool, bool) {
	old := document.Elements
	lists := listCloses(document)
	index := make([]int, len(old))
	inserted := make([]bool, len(next))
	j := 0
	for i, element := range old {
		if j < len(next) && insertedTrailingComma(old, lists, i, next[j]) {
			inserted[j] = true
			j++
		}
		if element.Kind == Whitespace {
			if j < len(next) && next[j].Kind == Whitespace {
				index[i] = j
				j++
			} else {
				index[i] = -1
			}
			continue
		}
		if j < len(next) && next[j].Kind == Whitespace {
			j++
		}
		if removedTrailingComma(old, lists, i, next, j) {
			index[i] = -1
			continue
		}
		if j >= len(next) || next[j].Kind != element.Kind || next[j].Token.Type != element.Token.Type {
			return nil, nil, false
		}
		if next[j].Text != element.Text && (element.Kind != Comment || CommentClass(next[j].Text) != CommentClass(element.Text)) {
			return nil, nil, false
		}
		index[i] = j
		j++
	}
	if j < len(next) && next[j].Kind == Whitespace {
		j++
	}
	return index, inserted, j == len(next)
}

// CommentClass is the part of a comment that decides how the parser treats
// it: a line comment (`//`, including `///`, which Sec 0.1 gives no
// documentation meaning), a documentation block comment (`/**`) or another
// block comment (`/*`). Comment text after it never affects the parse.
// Rules: rules/foundations/lexical_structure.md — §5.4.
func CommentClass(text string) string {
	switch {
	case strings.HasPrefix(text, "//"):
		return "//"
	case strings.HasPrefix(text, "/**"):
		return "/**"
	}
	return "/*"
}

// listCloses returns the closing delimiters of the comma-separated lists
// whose grammar permits a trailing comma, as the parser marked them: a
// parameter, attribute-argument, execution-requirement or other comma list,
// or a struct, union or enum body. A group is never taken for a list only
// because a comma appears directly inside it: type arguments, switch case
// labels and multi-binding statements hold commas but no trailing one.
func listCloses(document Document) map[int]bool {
	closes := map[int]bool{}
	for _, group := range document.Groups {
		if group.Close < 0 {
			continue
		}
		open := document.Elements[group.Open]
		if open.HasRole(CallableParameterListOpen) || open.HasRole(AttributeArgumentListOpen) || open.HasRole(ExecutionRequirementListOpen) || open.HasRole(CommaListOpen) || open.HasRole(commaBodyOpen) {
			closes[group.Close] = true
		}
	}
	return closes
}

// insertedTrailingComma reports a new comma token at old position i that the
// old elements do not have: the next old token closes a list (only whitespace
// and comments between) and the previous old token is neither a comma nor an
// opening delimiter. Such a trailing comma ends the list without changing its
// items.
func insertedTrailingComma(old []Element, lists map[int]bool, i int, candidate Element) bool {
	if candidate.Kind != Token || candidate.Token.Type != lexer.COMMA || (old[i].Kind == Token && old[i].Token.Type == lexer.COMMA) {
		return false
	}
	next := i
	for next < len(old) && old[next].Kind != Token {
		next++
	}
	if next == len(old) {
		return false
	}
	if !lists[next] {
		return false
	}
	previous := i - 1
	for previous >= 0 && old[previous].Kind != Token {
		previous--
	}
	if previous < 0 {
		return false
	}
	switch old[previous].Token.Type {
	case lexer.COMMA, lexer.LBRACE, lexer.LPAREN, lexer.LBRACKET:
		return false
	}
	return true
}

// removedTrailingComma reports an old trailing comma of a list (the next old
// token closes the list) that the new elements no longer have at j.
func removedTrailingComma(old []Element, lists map[int]bool, i int, next []Element, j int) bool {
	if old[i].Kind != Token || old[i].Token.Type != lexer.COMMA || (j < len(next) && next[j].Kind == Token && next[j].Token.Type == lexer.COMMA) {
		return false
	}
	close := i + 1
	for close < len(old) && old[close].Kind != Token {
		close++
	}
	return close < len(old) && lists[close]
}
