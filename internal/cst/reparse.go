package cst

import (
	"reflect"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// topLevelItem is one top-level item of a parse: its statements (one, or an
// import group's declarations) and the end of its last token.
type topLevelItem struct {
	first, last int
	end         int
}

// Reparse returns the parse of source built from p, an exact parse of an
// earlier version, by reparsing only the top-level items an edit touches and
// splicing them into p. The item before the edit is reparsed too, because
// its parse looks one token ahead into the edited item. Fragments are parsed
// (parser.ParseTopLevelFragment, with the file context the items before
// them give) until one ends where an old item ended, moved by the edit, with
// the same last token; everything after it is unchanged source. The new
// items' concrete document (elements, delimiter groups, roles, syntax nodes,
// trivia, line facts) is projected on its own and spliced between the kept
// prefix, which is shared with p, and the moved suffix; the AST, parser
// result and comment attachments are spliced the same way, so the result
// equals a fresh parse of source, AST positions included.
//
// It refuses, and the caller parses source, when p is not an exact valid
// parse, when the edit touches the first item, a module header, an import,
// a target directive or another compiler directive, when the reparsed items
// hold one, or when any reparsed item reports a diagnostic, warning or
// recovery.
//
// Rules:
//   - rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2)
//   - rules/foundations/grammar.md — CompilationUnit
func (p ParsedDocument) Reparse(source string) (ParsedDocument, bool) {
	old := p.Document
	if p.Malformed || p.Program == nil || p.Parse.Program != p.Program || p.Parse.HasErrors || len(p.Parse.Diagnostics) > 0 ||
		len(p.Parse.Warnings) > 0 || len(p.Parse.Recovery) > 0 || old.origins != nil || len(old.Recovery) > 0 ||
		len(old.Protected) > 0 || len(old.UnmatchedClosers) > 0 || len(old.Diagnostics) > 0 || len(old.Syntax) == 0 {
		return ParsedDocument{}, false
	}
	previousText := old.Text()
	if previousText == source {
		return p, true
	}
	items, ok := topLevelItems(old, p.Program)
	if !ok || len(items) == 0 {
		return ParsedDocument{}, false
	}

	// The edit replaces previousText[start:oldEnd] with source[start:newEnd].
	start := 0
	for start < len(previousText) && start < len(source) && previousText[start] == source[start] {
		start++
	}
	suffix := 0
	for suffix < len(previousText)-start && suffix < len(source)-start && previousText[len(previousText)-1-suffix] == source[len(source)-1-suffix] {
		suffix++
	}
	oldEnd, newEnd := len(previousText)-suffix, len(source)-suffix
	delta := len(source) - len(previousText)

	touched := sort.Search(len(items), func(i int) bool { return items[i].end >= start })
	if touched == 0 {
		return ParsedDocument{}, false
	}
	for i := touched; i < len(items) && (i == touched || items[i-1].end <= oldEnd); i++ {
		if !reparsableItem(p.Program.Statements[items[i].first : items[i].last+1]) {
			return ParsedDocument{}, false
		}
	}
	guard := touched - 1
	context := parser.FragmentContext{HasStatements: guard > 0, AtFileStart: true}
	for _, statement := range p.Program.Statements[:items[guard].first] {
		if _, comment := statement.(*ast.CommentStatement); !comment {
			context.AtFileStart = false
		}
		if target, ok := statement.(*ast.TargetDirective); ok {
			context.FileTarget = target
		}
	}
	previous := -1
	if guard > 0 {
		previous = elementEndingAt(old, items[guard-1].end)
		if previous < 0 {
			return ParsedDocument{}, false
		}
		context.Previous = old.Elements[previous].Token
	}

	// Reparse until a fragment ends on an old item boundary past the edit.
	var fragments []parser.Fragment
	aligned := -1 // the last replaced old item; len(items) when the rest of the file is replaced
	for aligned < 0 {
		fragment, ok := parser.ParseTopLevelFragment(source, old.EOF.File, context)
		if !ok || fragment.HasErrors || len(fragment.Diagnostics) > 0 || len(fragment.Warnings) > 0 || len(fragment.Recovery) > 0 {
			return ParsedDocument{}, false
		}
		if len(fragments) > 0 && !reparsableItem(fragment.Statements) {
			return ParsedDocument{}, false
		}
		fragments = append(fragments, fragment)
		if len(fragment.Statements) == 0 {
			aligned = len(items)
			break
		}
		last := fragment.Tokens[len(fragment.Tokens)-1]
		if fragment.End >= newEnd {
			k := sort.Search(len(items), func(i int) bool { return items[i].end >= fragment.End-delta })
			if k < len(items) && k >= touched && items[k].end == fragment.End-delta {
				if index := elementEndingAt(old, items[k].end); index >= 0 && old.Elements[index].Token.Type == last.Type && old.Elements[index].Text == last.Lexeme {
					aligned = k
					break
				}
			}
		}
		context.Previous = last
		context.HasStatements = true
		for _, statement := range fragment.Statements {
			if _, comment := statement.(*ast.CommentStatement); !comment {
				context.AtFileStart = false
			}
		}
		context.FileTarget = fragment.FileTarget
	}
	return p.splice(source, items, guard, aligned, previous, fragments)
}

// topLevelItems groups the statements of program into items by their syntax
// spans: an import group's declarations share one span.
func topLevelItems(document Document, program *ast.Program) ([]topLevelItem, bool) {
	var items []topLevelItem
	for i, statement := range program.Statements {
		span, ok := document.SyntaxSpan(statement)
		if !ok {
			return nil, false
		}
		if len(items) > 0 {
			previousSpan, _ := document.SyntaxSpan(program.Statements[i-1])
			// The members of a declaration group belong to the group's item.
			group, grouped := program.Statements[items[len(items)-1].first].(*ast.TargetGroup)
			if previousSpan == span || grouped && group.Contains(document.Elements[firstElementAt(document, span.Start)].Token) {
				items[len(items)-1].last = i
				continue
			}
		}
		items = append(items, topLevelItem{first: i, last: i, end: span.End})
	}
	return items, true
}

// firstElementAt returns the index of the element that starts at offset or
// the next one after it.
func firstElementAt(document Document, offset int) int {
	return min(sort.Search(len(document.Elements), func(i int) bool { return document.Elements[i].Span.Start >= offset }), len(document.Elements)-1)
}

// reparsableItem reports statements whose reparse cannot change the file
// context of later items: no module header, import or compiler directive.
func reparsableItem(statements []ast.Statement) bool {
	for _, statement := range statements {
		switch statement.(type) {
		case *ast.ModuleStatement, *ast.ImportStatement, *ast.MLIRImportStatement, *ast.TargetDirective:
			return false
		}
		if strings.HasSuffix(reflect.TypeOf(statement).Elem().Name(), "Directive") {
			return false
		}
	}
	return true
}

// elementEndingAt returns the index of the token or comment element that ends
// at offset, or -1.
func elementEndingAt(document Document, offset int) int {
	i := sort.Search(len(document.Elements), func(i int) bool { return document.Elements[i].Span.End >= offset })
	if i < len(document.Elements) && document.Elements[i].Span.End == offset && document.Elements[i].Kind != Whitespace {
		return i
	}
	return -1
}

// splice builds the new parse: old items before guard (and the previous
// element) are kept, the fragments replace items guard..aligned, and the
// rest moves by the edit.
func (p ParsedDocument) splice(source string, items []topLevelItem, guard, aligned, previous int, fragments []parser.Fragment) (ParsedDocument, bool) {
	old := p.Document
	regionStart := 0
	if previous >= 0 {
		regionStart = old.Elements[previous].Span.End
	}
	// The boundary after which source is unchanged.
	oldBoundary, newBoundary := len(old.Text()), len(source)
	lastFragment := fragments[len(fragments)-1]
	if aligned < len(items) {
		oldBoundary, newBoundary = items[aligned].end, lastFragment.End
	}
	delta := newBoundary - oldBoundary

	// The new items' concrete document, projected on its own. It starts with
	// the previous element, so a trailing comment at the region start finds
	// its anchor.
	sub, subStart, ok := fragmentDocument(old, source, previous, regionStart, newBoundary, fragments, aligned == len(items))
	if !ok {
		return ParsedDocument{}, false
	}

	// Element indexes.
	suffixStart := sort.Search(len(old.Elements), func(i int) bool { return old.Elements[i].Span.Start >= oldBoundary })
	base := previous + 1 + len(sub.Elements) - subStart
	oldLast, newLast := -1, -1
	if aligned < len(items) {
		oldLast = elementEndingAt(old, oldBoundary)
		newLast = base - 1
		if oldLast < 0 || sub.Elements[len(sub.Elements)-1].Span.End != newBoundary {
			return ParsedDocument{}, false
		}
	}
	elementIndex := make([]int, len(old.Elements)+1)
	for i := range old.Elements {
		switch {
		case i <= previous:
			elementIndex[i] = i
		case i >= suffixStart:
			elementIndex[i] = base + i - suffixStart
		case i == oldLast:
			elementIndex[i] = newLast
		default:
			elementIndex[i] = -1
		}
	}
	mergedLength := base + len(old.Elements) - suffixStart
	elementIndex[len(old.Elements)] = mergedLength
	subIndex := func(j int) int {
		if j < subStart {
			return previous
		}
		return previous + 1 + j - subStart
	}

	// Line and column of the boundary, for moving suffix tokens.
	oldLine, oldColumn := old.EOF.Line, old.EOF.Column
	if oldLast >= 0 {
		oldLine, oldColumn = old.Elements[oldLast].Token.EndPosition()
	}
	var newLine, newColumn int
	if aligned < len(items) {
		newLine, newColumn = sub.Elements[len(sub.Elements)-1].Token.EndPosition()
	} else {
		newLine, newColumn = sub.EOF.Line, sub.EOF.Column
	}
	move := func(token lexer.Token) lexer.Token {
		if token.Line == 0 {
			return token
		}
		if token.Line == oldLine {
			token.Column += newColumn - oldColumn
		}
		if token.EndLine == oldLine {
			token.EndColumn += newColumn - oldColumn
		}
		token.Line += newLine - oldLine
		if token.EndLine != 0 {
			token.EndLine += newLine - oldLine
		}
		token.ByteStart += delta
		token.ByteEnd += delta
		return token
	}

	document := old
	document.origins = nil
	document.Elements = make([]Element, 0, mergedLength)
	document.Elements = append(document.Elements, old.Elements[:previous+1]...)
	document.Elements = append(document.Elements, sub.Elements[subStart:]...)
	for _, element := range old.Elements[suffixStart:] {
		element.Span = Span{element.Span.Start + delta, element.Span.End + delta}
		element.Token = move(element.Token)
		document.Elements = append(document.Elements, element)
	}
	document.EOF = move(old.EOF)
	if aligned == len(items) {
		document.EOF = sub.EOF
	}

	// Delimiter groups, in opener order.
	prefixGroups := sort.Search(len(old.Groups), func(i int) bool { return old.Groups[i].Open > previous })
	suffixGroups := sort.Search(len(old.Groups), func(i int) bool { return old.Groups[i].Open >= suffixStart })
	for _, group := range old.Groups[:prefixGroups] {
		if group.Close > previous {
			return ParsedDocument{}, false
		}
	}
	groupIndex := func(i int) int {
		switch {
		case i < 0 || i < prefixGroups:
			return i
		case i >= suffixGroups:
			return prefixGroups + len(sub.Groups) + i - suffixGroups
		}
		return -2
	}
	document.Groups = make([]DelimiterGroup, 0, prefixGroups+len(sub.Groups)+len(old.Groups)-suffixGroups)
	document.Groups = append(document.Groups, old.Groups[:prefixGroups]...)
	for _, group := range sub.Groups {
		if group.Open < subStart || group.Close < 0 {
			return ParsedDocument{}, false
		}
		group.Open, group.Close = subIndex(group.Open), subIndex(group.Close)
		if group.Parent >= 0 {
			group.Parent += prefixGroups
		}
		document.Groups = append(document.Groups, group)
	}
	for _, group := range old.Groups[suffixGroups:] {
		group.Open, group.Close = elementIndex[group.Open], elementIndex[group.Close]
		group.Parent = groupIndex(group.Parent)
		group.Span = Span{group.Span.Start + delta, group.Span.End + delta}
		if group.Parent == -2 {
			return ParsedDocument{}, false
		}
		document.Groups = append(document.Groups, group)
	}

	if len(document.Groups) == 0 {
		document.Groups = nil
	}

	// The AST: prefix statements are shared, suffix statements are copied
	// with moved tokens.
	mover := tokenMover{old: old, next: document, index: elementIndex[:len(old.Elements)]}
	for i, element := range old.Elements {
		if element.Token.Line > 0 {
			mover.lexed = append(mover.lexed, i)
		}
	}
	copier := astCopier{token: mover.move, pointers: map[astPointer]reflect.Value{}}
	program := &ast.Program{SourceProvenance: p.Program.SourceProvenance}
	keptStatements := items[guard].first
	program.Statements = append(program.Statements, p.Program.Statements[:keptStatements]...)
	for _, fragment := range fragments {
		program.Statements = append(program.Statements, fragment.Statements...)
	}
	if aligned < len(items) {
		for _, statement := range p.Program.Statements[items[aligned].last+1:] {
			program.Statements = append(program.Statements, copier.value(reflect.ValueOf(&statement).Elem()).Interface().(ast.Statement))
		}
	}
	for _, attachment := range p.Program.Documentation {
		if attachment.Comments[0].ByteStart < regionStart {
			program.Documentation = append(program.Documentation, attachment)
		}
	}
	for _, fragment := range fragments {
		program.Documentation = append(program.Documentation, fragment.Documentation...)
	}
	for _, attachment := range p.Program.Documentation {
		if attachment.Comments[0].ByteStart >= oldBoundary {
			program.Documentation = append(program.Documentation, copier.value(reflect.ValueOf(attachment)).Interface().(ast.DocumentationAttachment))
		}
	}
	program.Comments = []ast.CommentAttachment{}
	for _, attachment := range p.Program.Comments {
		if attachment.Comments[0].ByteStart < regionStart {
			program.Comments = append(program.Comments, attachment)
		}
	}
	for _, fragment := range fragments {
		program.Comments = append(program.Comments, fragment.Comments...)
	}
	for _, attachment := range p.Program.Comments {
		if attachment.Comments[0].ByteStart >= oldBoundary {
			program.Comments = append(program.Comments, copier.value(reflect.ValueOf(attachment)).Interface().(ast.CommentAttachment))
		}
	}
	if copier.failed {
		return ParsedDocument{}, false
	}
	result := p.Parse
	result.Program = program

	// Syntax nodes, in source order: the root, the prefix, the new items,
	// the suffix.
	prefixNodes := sort.Search(len(old.Syntax), func(i int) bool { return i > 0 && old.Syntax[i].Span.Start >= regionStart })
	suffixNodes := sort.Search(len(old.Syntax), func(i int) bool { return i > 0 && old.Syntax[i].Span.Start >= oldBoundary })
	newNodes := len(sub.Syntax) - 1
	syntaxIndex := func(i int) int {
		switch {
		case i < prefixNodes:
			return i
		case i >= suffixNodes:
			return prefixNodes + newNodes + i - suffixNodes
		}
		return -2
	}
	subSyntax := func(j int) int {
		if j <= 0 {
			return j
		}
		return prefixNodes + j - 1
	}
	mapList := func(list []int, index func(int) int) ([]int, bool) {
		if list == nil {
			return nil, true
		}
		result := make([]int, len(list))
		for k, value := range list {
			if result[k] = index(value); result[k] == -2 {
				return nil, false
			}
		}
		return result, true
	}
	document.Syntax = make([]SyntaxNode, 0, prefixNodes+newNodes+len(old.Syntax)-suffixNodes)
	document.Syntax = append(document.Syntax, old.Syntax[:prefixNodes]...)
	root := old.Syntax[0]
	root.Span.End = document.EOF.ByteStart
	root.Last = mergedLength - 1
	root.Children = nil
	root.Groups = nil
	for _, child := range old.Syntax[0].Children {
		if child < prefixNodes {
			root.Children = append(root.Children, child)
		}
	}
	for _, child := range sub.Syntax[0].Children {
		root.Children = append(root.Children, subSyntax(child))
	}
	for _, child := range old.Syntax[0].Children {
		if child >= suffixNodes {
			root.Children = append(root.Children, syntaxIndex(child))
		}
	}
	for _, group := range old.Syntax[0].Groups {
		if group < prefixGroups {
			root.Groups = append(root.Groups, group)
		}
	}
	for _, group := range sub.Syntax[0].Groups {
		root.Groups = append(root.Groups, prefixGroups+group)
	}
	for _, group := range old.Syntax[0].Groups {
		if group >= suffixGroups {
			root.Groups = append(root.Groups, groupIndex(group))
		}
	}
	document.Syntax[0] = root
	for _, node := range sub.Syntax[1:] {
		node.Parent = subSyntax(node.Parent)
		node.Children, _ = mapList(node.Children, subSyntax)
		node.Groups, _ = mapList(node.Groups, func(g int) int { return prefixGroups + g })
		if node.First >= 0 {
			node.First, node.Last = subIndex(node.First), subIndex(node.Last)
		}
		document.Syntax = append(document.Syntax, node)
	}
	for _, node := range old.Syntax[suffixNodes:] {
		var childrenOK, groupsOK bool
		node.Parent = syntaxIndex(node.Parent)
		node.Children, childrenOK = mapList(node.Children, syntaxIndex)
		node.Groups, groupsOK = mapList(node.Groups, groupIndex)
		if node.First >= 0 {
			node.First, node.Last = elementIndex[node.First], elementIndex[node.Last]
			if node.First < 0 || node.Last < 0 {
				return ParsedDocument{}, false
			}
		}
		node.Span = Span{node.Span.Start + delta, node.Span.End + delta}
		if !childrenOK || !groupsOK || node.Parent == -2 {
			return ParsedDocument{}, false
		}
		document.Syntax = append(document.Syntax, node)
	}
	document.syntaxByAST = make(map[ast.Node]int, len(old.syntaxByAST)+len(sub.syntaxByAST))
	document.syntaxByAST[program] = 0
	for node, index := range old.syntaxByAST {
		switch {
		case index == 0:
		case index < prefixNodes:
			document.syntaxByAST[node] = index
		case index >= suffixNodes:
			copied, ok := copier.pointers[pointerKey(reflect.ValueOf(node))]
			if !ok {
				return ParsedDocument{}, false
			}
			document.syntaxByAST[copied.Interface().(ast.Node)] = syntaxIndex(index)
		}
	}
	for node, index := range sub.syntaxByAST {
		if index > 0 {
			document.syntaxByAST[node] = subSyntax(index)
		}
	}

	// Trivia: comment attachments and the owner of every trivia element.
	owner := func(span Span) int { return document.syntaxOwner(span) }
	document.Trivia = nil
	for _, attachment := range old.Trivia {
		if len(attachment.Elements) > 0 && attachment.Elements[0] <= previous {
			document.Trivia = append(document.Trivia, attachment)
		}
	}
	for _, attachment := range sub.Trivia {
		elements := make([]int, len(attachment.Elements))
		for k, element := range attachment.Elements {
			elements[k] = subIndex(element)
		}
		attachment.Elements = elements
		if attachment.Anchor >= 0 {
			attachment.Anchor = subIndex(attachment.Anchor)
			attachment.Syntax = owner(document.Elements[attachment.Anchor].Span)
		}
		document.Trivia = append(document.Trivia, attachment)
	}
	for _, attachment := range old.Trivia {
		if len(attachment.Elements) == 0 || attachment.Elements[0] < suffixStart {
			continue
		}
		elements := make([]int, len(attachment.Elements))
		for k, element := range attachment.Elements {
			elements[k] = elementIndex[element]
		}
		attachment.Elements = elements
		if attachment.Anchor >= 0 {
			if attachment.Anchor = elementIndex[attachment.Anchor]; attachment.Anchor < 0 {
				return ParsedDocument{}, false
			}
			if attachment.Syntax = syntaxIndex(attachment.Syntax); attachment.Syntax == -2 {
				attachment.Syntax = owner(document.Elements[attachment.Anchor].Span)
			}
		}
		document.Trivia = append(document.Trivia, attachment)
	}
	document.TriviaOwners = make([]int, 0, mergedLength)
	document.TriviaOwners = append(document.TriviaOwners, old.TriviaOwners[:previous+1]...)
	for _, value := range sub.TriviaOwners[subStart:] {
		document.TriviaOwners = append(document.TriviaOwners, subSyntax(value))
	}
	for _, value := range old.TriviaOwners[suffixStart:] {
		document.TriviaOwners = append(document.TriviaOwners, syntaxIndex(value))
	}
	for i, value := range document.TriviaOwners {
		if value == -2 {
			document.TriviaOwners[i] = owner(document.Elements[i].Span)
		}
	}

	// Line facts: the index-based extents, then the facts derived from them.
	spliceExtents := func(oldExtents, subExtents []elementExtent) ([]elementExtent, bool) {
		var result []elementExtent
		for _, extent := range oldExtents {
			if extent.Anchor <= previous {
				result = append(result, extent)
			}
		}
		for _, extent := range subExtents {
			if extent.Anchor < subStart {
				return nil, false
			}
			extent.Anchor = subIndex(extent.Anchor)
			if extent.Last >= len(sub.Elements) {
				extent.Last = mergedLength
			} else if extent.Last >= 0 {
				extent.Last = subIndex(extent.Last)
			}
			result = append(result, extent)
		}
		for _, extent := range oldExtents {
			if extent.Anchor >= suffixStart {
				extent.Anchor = elementIndex[extent.Anchor]
				if extent.Last >= 0 {
					extent.Last = elementIndex[extent.Last]
				}
				result = append(result, extent)
			}
		}
		return result, true
	}
	if document.continuationAnchors, ok = spliceExtents(old.continuationAnchors, sub.continuationAnchors); !ok {
		return ParsedDocument{}, false
	}
	if document.bindingExtents, ok = spliceExtents(old.bindingExtents, sub.bindingExtents); !ok {
		return ParsedDocument{}, false
	}
	document.applyLineFacts()
	return ParsedDocument{Document: document, Program: program, Parse: result}, true
}

// fragmentDocument projects the reparsed items on their own: the previous
// element (index 0 when present), then every element of source from
// regionStart to end, with the delimiter groups, syntax, roles and trivia
// the whole-file projection gives them. It returns the index of the first
// new element.
func fragmentDocument(old Document, source string, previous, regionStart, end int, fragments []parser.Fragment, toEOF bool) (Document, int, bool) {
	sub := Document{}
	subStart := 0
	if previous >= 0 {
		sub.Elements = append(sub.Elements, old.Elements[previous])
		sub.Elements[0].Roles = nil
		subStart = 1
	}
	at := regionStart
	if regionStart == 0 && strings.HasPrefix(source, "\xef\xbb\xbf") {
		sub.Elements = append(sub.Elements, Element{Kind: BOM, Span: Span{0, 3}, Text: source[:3]})
		at = 3
	}
	for _, fragment := range fragments {
		for _, token := range fragment.Tokens {
			if token.ByteStart < at || token.ByteEnd > end {
				return Document{}, 0, false
			}
			if at < token.ByteStart {
				sub.appendTrivia(source, at, token.ByteStart)
			}
			kind := Token
			switch token.Type {
			case lexer.COMMENT:
				kind = Comment
			case lexer.ILLEGAL:
				return Document{}, 0, false
			}
			sub.Elements = append(sub.Elements, Element{Kind: kind, Span: Span{token.ByteStart, token.ByteEnd}, Text: source[token.ByteStart:token.ByteEnd], Token: token})
			at = token.ByteEnd
		}
	}
	if toEOF {
		if at < len(source) {
			sub.appendTrivia(source, at, len(source))
		}
		end = len(source)
	} else if at != end {
		return Document{}, 0, false
	}
	// The EOF that closes the projection: the real EOF when the region runs
	// to the end of the file.
	sub.EOF = lexer.Token{Type: lexer.EOF, File: old.EOF.File, ByteStart: end, ByteEnd: end}
	if toEOF {
		// The lexer's own EOF after the last token or comment.
		last := len(sub.Elements) - 1
		for last >= 0 && sub.Elements[last].Token.Line == 0 {
			last--
		}
		if last < 0 {
			return Document{}, 0, false
		}
		l := lexer.NewWithFile(source, old.EOF.File)
		line, column := sub.Elements[last].Token.EndPosition()
		if !l.Seek(sub.Elements[last].Span.End, line, column) {
			return Document{}, 0, false
		}
		if sub.EOF = l.NextToken(); sub.EOF.Type != lexer.EOF {
			return Document{}, 0, false
		}
	}
	sub.buildDelimiterGroups(end)
	if len(sub.UnmatchedClosers) > 0 && (len(sub.UnmatchedClosers) > 1 || sub.UnmatchedClosers[0] != 0 || subStart == 0) {
		return Document{}, 0, false
	}
	sub.UnmatchedClosers = nil
	program := &ast.Program{}
	snapshot := parser.SyntaxSnapshot{Ranges: []parser.SyntaxRange{{Node: program, Start: 0, End: end, Complete: true}}}
	if previous >= 0 {
		snapshot.Ranges[0].Start = old.Elements[previous].Span.Start
	}
	for _, fragment := range fragments {
		program.Statements = append(program.Statements, fragment.Statements...)
		program.Comments = append(program.Comments, fragment.Comments...)
		program.Documentation = append(program.Documentation, fragment.Documentation...)
		snapshot.Ranges = append(snapshot.Ranges, fragment.Syntax...)
	}
	for _, element := range sub.Elements {
		if element.Kind == Token || element.Kind == Comment || element.Kind == Error {
			snapshot.Tokens = append(snapshot.Tokens, element.Token)
		}
	}
	snapshot.Tokens = append(snapshot.Tokens, sub.EOF)
	if !sub.ApplySyntax(snapshot) {
		return Document{}, 0, false
	}
	sub.ApplyProgramRoles(program)
	sub.applyLayoutRoles(program)
	sub.ApplyTrivia(program.Comments)
	return sub, subStart, true
}
