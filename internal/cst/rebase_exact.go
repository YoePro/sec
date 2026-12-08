package cst

import (
	"reflect"
	"sort"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

type parserResult = parser.ParseResult

// RebaseExact carries a parse forward like Rebase and also moves the AST, the
// parser result and the comment attachments to the new source, so the result
// carries the AST positions a fresh parse of that source has and its
// consumers may read them directly. lexed is Build of the new source with the
// parsed document's file; RebaseExact takes it over.
//
// The shared parser reads line structure (statement ends, continuation
// lines, blank lines between comment groups) and token adjacency, so a
// whitespace edit can change the parse. RebaseExact therefore also refuses
// unless every gap before a non-whitespace element keeps its number of line
// breaks and whether it holds any whitespace at all, and every element keeps
// its own number of line breaks: indentation, spacing within a line and
// comment text may change. The AST records list commas, so a trailing comma
// that Rebase accepts is refused here. A parse that reported warnings or
// diagnostics is never carried forward, because their text may name
// positions.
//
// Rules:
//   - rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2), § 29(1)
func (p ParsedDocument) RebaseExact(lexed Document) (ParsedDocument, bool) {
	old := p.Document
	if old.origins != nil || len(p.Parse.Diagnostics) > 0 || len(p.Parse.Warnings) > 0 || len(old.ParserDiagnostics) > 0 || p.Parse.Program != p.Program {
		return ParsedDocument{}, false
	}
	rebased, index, ok := p.rebaseLexed(lexed)
	if !ok || !sameLineStructure(old, rebased.Document, index) {
		return ParsedDocument{}, false
	}
	moved := tokenMover{old: old, next: rebased.Document, index: index}
	for i, element := range old.Elements {
		if element.Token.Line > 0 {
			moved.lexed = append(moved.lexed, i)
		}
	}
	copier := astCopier{token: moved.move, pointers: map[astPointer]reflect.Value{}}
	result := copier.value(reflect.ValueOf(p.Parse)).Interface().(parserResult)
	if copier.failed {
		return ParsedDocument{}, false
	}
	document := rebased.Document
	document.origins = nil
	document.syntaxByAST = make(map[ast.Node]int, len(old.syntaxByAST))
	for node, syntax := range old.syntaxByAST {
		copied, ok := copier.pointers[pointerKey(reflect.ValueOf(node))]
		if !ok {
			return ParsedDocument{}, false
		}
		document.syntaxByAST[copied.Interface().(ast.Node)] = syntax
	}
	return ParsedDocument{Document: document, Program: result.Program, Parse: result, Malformed: false}, true
}

// sameLineStructure reports whether every non-whitespace element was kept,
// none was added (the AST records list commas, so a trailing comma may not
// change), the gap before each has the same number of line breaks and the
// same emptiness as before, and each spans as many lines as before.
func sameLineStructure(old, next Document, index []int) bool {
	previousOld, previousNext, kept := 0, 0, 0
	for i, element := range old.Elements {
		if element.Kind == Whitespace {
			continue
		}
		j := index[i]
		if j < 0 {
			return false
		}
		counterpart := next.Elements[j]
		if lineBreaks(element.Text) != lineBreaks(counterpart.Text) {
			return false
		}
		oldGap := whitespaceBefore(old.Elements, i, previousOld)
		nextGap := whitespaceBefore(next.Elements, j, previousNext)
		if (oldGap == "") != (nextGap == "") || lineBreaks(oldGap) != lineBreaks(nextGap) {
			return false
		}
		previousOld, previousNext = i+1, j+1
		kept++
	}
	for _, element := range next.Elements {
		if element.Kind != Whitespace {
			kept--
		}
	}
	return kept == 0
}

// whitespaceBefore joins the whitespace elements between from and at; a
// trailing comma inserted or removed in between is not whitespace and does
// not count.
func whitespaceBefore(elements []Element, at, from int) string {
	gap := ""
	for k := from; k < at; k++ {
		if elements[k].Kind == Whitespace {
			gap += elements[k].Text
		}
	}
	return gap
}

// lineBreaks counts line breaks the way the lexer does: LF, CRLF and a bare CR
// each end one line.
func lineBreaks(text string) int {
	count := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\n':
			count++
		case '\r':
			count++
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
		}
	}
	return count
}

// tokenMover moves an AST token of the old source to the new one. Line and
// column locate the element that holds the token; its byte offsets move with
// that element when they agree with the line and column (an interpolation
// fragment's tokens count bytes from the fragment, which a fresh parse
// repeats unchanged).
type tokenMover struct {
	old, next Document
	index     []int
	// lexed lists the old elements the lexer produced (tokens and
	// comments), in source order; whitespace carries no line or column.
	lexed []int
}

type position struct{ line, column int }

func before(a, b position) bool { return a.line < b.line || a.line == b.line && a.column < b.column }

func (m tokenMover) move(token lexer.Token) (lexer.Token, bool) {
	if token.Line == 0 && token.ByteStart == 0 && token.ByteEnd == 0 {
		return token, true
	}
	if token.Type == lexer.EOF || token.Line == m.old.EOF.Line && token.Column == m.old.EOF.Column && token.ByteStart == m.old.EOF.ByteStart {
		moved := m.next.EOF
		moved.File, moved.Type, moved.Lexeme = token.File, token.Type, token.Lexeme
		return moved, true
	}
	start := position{token.Line, token.Column}
	i, ok := m.containing(start, false)
	if !ok {
		return lexer.Token{}, false
	}
	from, to := m.old.Elements[i], m.next.Elements[m.index[i]]
	whole := token.ByteStart == from.Span.Start && token.ByteEnd == from.Span.End && start == position{from.Token.Line, from.Token.Column}
	if from.Text != to.Text && !whole {
		return lexer.Token{}, false
	}
	moved := token
	if whole {
		moved.Line, moved.Column, moved.EndLine, moved.EndColumn = to.Token.Line, to.Token.Column, to.Token.EndLine, to.Token.EndColumn
		moved.ByteStart, moved.ByteEnd = to.Span.Start, to.Span.End
		if token.Lexeme == from.Text {
			moved.Lexeme = to.Text
		}
		return moved, true
	}
	moved.Line, moved.Column = shiftPosition(start, from, to)
	if offset, ok := byteOffset(from, start); ok && offset == token.ByteStart {
		moved.ByteStart += to.Span.Start - from.Span.Start
	}
	if token.EndLine == 0 {
		return moved, true
	}
	end := position{token.EndLine, token.EndColumn}
	k, ok := m.containing(end, true)
	if !ok {
		return lexer.Token{}, false
	}
	endFrom, endTo := m.old.Elements[k], m.next.Elements[m.index[k]]
	if endFrom.Text != endTo.Text && end != (position{endFrom.Token.EndLine, endFrom.Token.EndColumn}) {
		return lexer.Token{}, false
	}
	if end == (position{endFrom.Token.EndLine, endFrom.Token.EndColumn}) {
		moved.EndLine, moved.EndColumn = endTo.Token.EndLine, endTo.Token.EndColumn
	} else {
		moved.EndLine, moved.EndColumn = shiftPosition(end, endFrom, endTo)
	}
	if offset, ok := byteOffset(endFrom, end); ok && offset == token.ByteEnd {
		moved.ByteEnd += endTo.Span.Start - endFrom.Span.Start
	}
	return moved, true
}

// containing finds the lexed old element whose line/column range holds at
// (its end included when end is set) and that the rebase kept.
func (m tokenMover) containing(at position, end bool) (int, bool) {
	lexed := m.lexed
	k := sort.Search(len(lexed), func(k int) bool {
		start := position{m.old.Elements[lexed[k]].Token.Line, m.old.Elements[lexed[k]].Token.Column}
		return before(at, start) || end && at == start
	}) - 1
	if k < 0 {
		return 0, false
	}
	i := lexed[k]
	if m.index[i] < 0 {
		return 0, false
	}
	stop := position{m.old.Elements[i].Token.EndLine, m.old.Elements[i].Token.EndColumn}
	if before(at, stop) || end && at == stop {
		return i, true
	}
	return 0, false
}

// shiftPosition moves a position inside from to the same place inside to:
// the element's first line moves by the element's line and column change,
// later lines only by its line change.
func shiftPosition(at position, from, to Element) (int, int) {
	line := at.line + to.Token.Line - from.Token.Line
	if at.line == from.Token.Line {
		return line, at.column + to.Token.Column - from.Token.Column
	}
	return line, at.column
}

// byteOffset is the source offset of a line/column inside element, counting
// columns in runes as the lexer does.
func byteOffset(element Element, at position) (int, bool) {
	line, column := element.Token.Line, element.Token.Column
	for offset, r := range element.Text {
		if line == at.line && column == at.column {
			return element.Span.Start + offset, true
		}
		switch r {
		case '\n':
			line, column = line+1, 1
		case '\r':
			if offset+1 < len(element.Text) && element.Text[offset+1] == '\n' {
				continue // the LF that follows ends the line
			}
			line, column = line+1, 1
		default:
			column++
		}
	}
	if line == at.line && column == at.column {
		return element.Span.End, true
	}
	return 0, false
}

// astCopier deep-copies a parser result through exported fields, pointers,
// interfaces, slices, arrays and maps, moving every lexer.Token. Shared
// pointers stay shared in the copy; math/big literal values are shared with
// the original. A value it cannot copy faithfully (an
// unexported field holding references, a function or a channel) or a token
// that cannot move marks the copy failed.
type astCopier struct {
	token    func(lexer.Token) (lexer.Token, bool)
	pointers map[astPointer]reflect.Value
	failed   bool
}

type astPointer struct {
	address uintptr
	kind    reflect.Type
}

func pointerKey(value reflect.Value) astPointer {
	return astPointer{value.Pointer(), value.Type()}
}

var tokenType = reflect.TypeOf(lexer.Token{})

func (c *astCopier) value(value reflect.Value) reflect.Value {
	switch value.Kind() {
	case reflect.Pointer:
		if value.IsNil() || value.Type().Elem().PkgPath() == "math/big" {
			// A literal's math/big value holds no position and is never
			// mutated after parsing; the copy shares it.
			return value
		}
		key := pointerKey(value)
		if copied, ok := c.pointers[key]; ok {
			return copied
		}
		copied := reflect.New(value.Type().Elem())
		c.pointers[key] = copied
		copied.Elem().Set(c.value(value.Elem()))
		return copied
	case reflect.Interface:
		if value.IsNil() {
			return value
		}
		copied := reflect.New(value.Type()).Elem()
		copied.Set(c.value(value.Elem()))
		return copied
	case reflect.Struct:
		if value.Type() == tokenType {
			moved, ok := c.token(value.Interface().(lexer.Token))
			c.failed = c.failed || !ok
			return reflect.ValueOf(moved)
		}
		copied := reflect.New(value.Type()).Elem()
		copied.Set(value)
		for i := 0; i < value.NumField(); i++ {
			if value.Type().Field(i).IsExported() {
				copied.Field(i).Set(c.value(value.Field(i)))
			} else if !plainValue(value.Type().Field(i).Type) {
				c.failed = true
			}
		}
		return copied
	case reflect.Slice:
		if value.IsNil() {
			return value
		}
		copied := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for i := 0; i < value.Len(); i++ {
			copied.Index(i).Set(c.value(value.Index(i)))
		}
		return copied
	case reflect.Array:
		copied := reflect.New(value.Type()).Elem()
		for i := 0; i < value.Len(); i++ {
			copied.Index(i).Set(c.value(value.Index(i)))
		}
		return copied
	case reflect.Map:
		if value.IsNil() {
			return value
		}
		copied := reflect.MakeMapWithSize(value.Type(), value.Len())
		iterator := value.MapRange()
		for iterator.Next() {
			copied.SetMapIndex(c.value(iterator.Key()), c.value(iterator.Value()))
		}
		return copied
	case reflect.Func, reflect.Chan, reflect.UnsafePointer:
		c.failed = c.failed || !value.IsNil()
		return value
	}
	return value
}

// plainValue reports a type whose copy shares nothing and holds no token.
func plainValue(kind reflect.Type) bool {
	switch kind.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128, reflect.String:
		return true
	case reflect.Array:
		return plainValue(kind.Elem())
	case reflect.Struct:
		if kind == tokenType {
			return false
		}
		for i := 0; i < kind.NumField(); i++ {
			if !plainValue(kind.Field(i).Type) {
				return false
			}
		}
		return true
	}
	return false
}
