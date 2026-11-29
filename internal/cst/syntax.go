package cst

import (
	"reflect"
	"sort"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// SyntaxNode is concrete grammar structure, not a second semantic AST.
// Kind identifies the parser production's AST category; Span retains its real
// delimiters and trivia. Children and Groups index this document's source
// hierarchy; First/Last reference its immutable source tape, including trivia.
// Complete false never authorizes a formatting rewrite.
// Rules: rules/tooling/formatter.md — §§5,25.
type SyntaxNode struct {
	Kind        string
	Span        Span
	Parent      int
	Children    []int
	Groups      []int
	First, Last int
	Complete    bool
}

// ApplySyntax replaces the grammatical layer from the shared parser. Every
// real token, comment and EOF must match this document before any range is
// admitted. No expression, declaration or delimiter grammar is reparsed here.
// Rules: rules/tooling/formatter.md — §5(2–6),§25.
func (d *Document) ApplySyntax(snapshot parser.SyntaxSnapshot) bool {
	d.Syntax = nil
	d.syntaxByAST = nil
	tokens := make([]lexer.Token, 0, len(d.Elements)+1)
	for _, element := range d.Elements {
		if element.Kind == Token || element.Kind == Comment || element.Kind == Error {
			tokens = append(tokens, element.Token)
		}
	}
	tokens = append(tokens, d.EOF)
	if !reflect.DeepEqual(tokens, snapshot.Tokens) || len(snapshot.Ranges) == 0 {
		return false
	}
	ranges := append([]parser.SyntaxRange(nil), snapshot.Ranges...)
	rank := func(node ast.Node) int {
		switch node.(type) {
		case *ast.Program:
			return 0
		case ast.Statement:
			return 1
		case ast.Expression:
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(ranges, func(i, j int) bool {
		a, b := ranges[i], ranges[j]
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		if a.End != b.End {
			return a.End > b.End
		}
		return rank(a.Node) < rank(b.Node)
	})
	d.syntaxByAST = map[ast.Node]int{}
	stack := []int{}
	for _, source := range ranges {
		if source.Node == nil || source.Start < 0 || source.End < source.Start || source.End > d.EOF.ByteStart {
			continue
		}
		kind := reflect.TypeOf(source.Node).Elem().Name()
		node := SyntaxNode{Kind: kind, Span: Span{source.Start, source.End}, Parent: -1, First: -1, Last: -1, Complete: source.Complete}
		first := sort.Search(len(d.Elements), func(i int) bool { return d.Elements[i].Span.End > node.Span.Start })
		last := sort.Search(len(d.Elements), func(i int) bool { return d.Elements[i].Span.Start >= node.Span.End }) - 1
		if first <= last && first < len(d.Elements) {
			node.First, node.Last = first, last
		}
		for len(stack) > 0 {
			parent := stack[len(stack)-1]
			outer := d.Syntax[parent]
			if outer.Span.Start <= node.Span.Start && outer.Span.End >= node.Span.End && !(outer.Span == node.Span && outer.Kind == node.Kind) {
				node.Parent = parent
				break
			}
			if outer.Span.End > node.Span.Start && outer.Span.End < node.Span.End {
				d.Syntax[parent].Complete = false
				node.Complete = false
			}
			stack = stack[:len(stack)-1]
		}
		index := len(d.Syntax)
		d.Syntax = append(d.Syntax, node)
		d.syntaxByAST[source.Node] = index
		if node.Parent >= 0 {
			d.Syntax[node.Parent].Children = append(d.Syntax[node.Parent].Children, index)
		}
		stack = append(stack, index)
	}
	// Each lexical delimiter group belongs to its innermost containing grammar
	// node. Missing closers stay concrete incomplete groups, never virtual bytes.
	for groupIndex, group := range d.Groups {
		owner := sort.Search(len(d.Syntax), func(i int) bool { return d.Syntax[i].Span.Start > group.Span.Start }) - 1
		for owner >= 0 {
			node := d.Syntax[owner]
			if node.Span.Start <= group.Span.Start && node.Span.End >= group.Span.End {
				break
			}
			owner = node.Parent
		}
		if owner >= 0 {
			d.Syntax[owner].Groups = append(d.Syntax[owner].Groups, groupIndex)
		}
	}

	return len(d.Syntax) > 0
}

// SyntaxSpan returns an exact parser-owned envelope for this parse association.
// The caller must keep the AST and document from the same parser snapshot.
// Rules: rules/tooling/formatter.md — §§5,25,28.
func (d Document) SyntaxSpan(node ast.Node) (Span, bool) {
	index, ok := d.syntaxByAST[node]
	if !ok || index >= len(d.Syntax) || !d.Syntax[index].Complete {
		return Span{}, false
	}
	return d.Syntax[index].Span, true
}
