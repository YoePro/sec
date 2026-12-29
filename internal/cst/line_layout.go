package cst

import (
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
)

const (
	switchLayoutOpen Role = "switch-layout-open"
	caseLayoutStart  Role = "case-layout-start"
	tableLayoutOpen  Role = "table-layout-open"
	enumLayoutOpen   Role = "enum-layout-open"
	// commaBodyOpen marks a struct, union or enum body, whose members a comma
	// may separate and end.
	commaBodyOpen Role = "comma-body-open"
)

// applyLayoutRoles identifies layout boundaries exclusively from parsed nodes.
// Braces in literals/comments and same-spelled ordinary identifiers are never
// declaration or switch boundaries.
// Rules: rules/tooling/formatter.md — §§5,9,12,15,18(10a),22.
func (d *Document) applyLayoutRoles(program *ast.Program) {
	indexes := map[int]int{}
	for i, e := range d.Elements {
		if e.Kind == Token {
			indexes[e.Span.Start] = i
		}
	}
	mark := func(i int, role Role) {
		if i >= 0 && i < len(d.Elements) {
			d.Elements[i].Roles = append(d.Elements[i].Roles, role)
		}
	}
	openAfter := func(token lexer.Token, after int) int {
		begin := sort.Search(len(d.Elements), func(i int) bool { return d.Elements[i].Span.Start >= max(token.ByteStart, after) })
		for i := begin; i < len(d.Elements); i++ {
			if d.Elements[i].Kind == Token && d.Elements[i].Token.Type == lexer.LBRACE {
				return i
			}
		}
		return -1
	}
	_ = walk.Inspect(program, func(value any) error {
		switch node := value.(type) {
		case *ast.TypeDeclStatement:
			if node.StructType != nil && !node.StructType.Bodyless || node.Union || node.RegisterType != nil {
				open := openAfter(node.Token, node.Token.ByteEnd)
				mark(open, tableLayoutOpen)
				if node.RegisterType == nil {
					mark(open, commaBodyOpen)
				}
			}
		case *ast.EnumDeclaration:
			if index, ok := indexes[node.BodyOpen.ByteStart]; ok && node.BodyOpen.Type == lexer.LBRACE {
				mark(index, tableLayoutOpen)
				mark(index, enumLayoutOpen)
				mark(index, commaBodyOpen)
			}
		case *ast.InterfaceDeclaration:
			mark(openAfter(node.Token, node.Token.ByteEnd), tableLayoutOpen)
		case *ast.SwitchStatement:
			subject, _ := d.SyntaxSpan(node.Subject)
			mark(openAfter(node.Token, subject.End), switchLayoutOpen)
		case *ast.SwitchCase:
			if index, ok := indexes[node.Token.ByteStart]; ok {
				mark(index, caseLayoutStart)
			}
		}
		return nil
	})
}

// LineLayout owns a physical line's structural indentation and trivia margins.
// Body excludes only real whitespace trivia. Continuations of a multiline
// literal are opaque program data, including tabs and trailing spaces.
// Rules: rules/tooling/formatter.md — §§5,6(8),8,12,18.
type LineLayout struct {
	Span, Body            Span
	Level                 int
	Opaque                bool
	Blank                 bool
	OpensBlock            bool
	ClosingBlock          bool
	first, last           int
	delta                 int
	switchOpen, caseStart bool
}

// LineLayout builds indentation from the real CST delimiter tokens and parser
// switch roles. Multiple delimiters on one physical continuation contribute one
// visual level; a closing-heavy handoff ending in `{` retains that body's level.
// Comments never contribute delimiters or masquerade as labels.
// Rules: rules/tooling/formatter.md — §§6–8,11,12,18(10a),19.
func (d Document) LineLayout() []LineLayout {
	text := d.Text()
	starts := []int{0}
	for i, b := range []byte(text) {
		if b == '\n' {
			starts = append(starts, i+1)
		}
	}
	lines := make([]LineLayout, len(starts))
	for i, start := range starts {
		end := len(text)
		if i+1 < len(starts) {
			end = starts[i+1] - 1
		}
		lines[i] = LineLayout{Span: Span{start, end}, Body: Span{end, start}, first: -1, last: -1, Blank: true}
	}
	lineOf := func(offset int) int {
		return sort.Search(len(starts), func(i int) bool { return starts[i] > offset }) - 1
	}
	for index, e := range d.Elements {
		if e.Kind == Whitespace || e.Kind == BOM {
			continue
		}
		first, last := lineOf(e.Span.Start), lineOf(max(e.Span.Start, e.Span.End-1))
		for line := first; line <= last; line++ {
			row := &lines[line]
			row.Blank = false
			row.Body.Start = min(row.Body.Start, max(row.Span.Start, e.Span.Start))
			row.Body.End = max(row.Body.End, min(row.Span.End, e.Span.End))
			if e.Kind == Token && last > first && line > first {
				row.Opaque = true
			}
		}
		if e.Kind != Token {
			continue
		}
		row := &lines[first]
		if row.first < 0 {
			row.first = index
		}
		row.last = index
		if index > 0 && d.Elements[index-1].Token.Type == lexer.MLIR_BODY && lineOf(d.Elements[index-1].Span.Start) < first {
			// § 33: the margin before the closing brace is the author's text.
			row.Opaque = true
		}
		switch e.Token.Type {
		case lexer.LBRACE, lexer.LPAREN, lexer.LBRACKET:
			row.delta++
		case lexer.RBRACE, lexer.RPAREN, lexer.RBRACKET:
			row.delta--
		}
		row.switchOpen = row.switchOpen || e.HasRole(switchLayoutOpen)
		row.caseStart = row.caseStart || e.HasRole(caseLayoutStart)
	}
	// Only standalone comment margin is formatter-owned inside a block token.
	for i := range lines {
		row := &lines[i]
		if !row.Blank && !row.Opaque && row.first < 0 {
			for row.Body.Start < row.Body.End && (text[row.Body.Start] == ' ' || text[row.Body.Start] == '\t') {
				row.Body.Start++
			}
		}
	}
	type branch struct {
		level  int
		active bool
	}
	var branches []branch
	depth := 0
	for i := range lines {
		row := &lines[i]
		level := depth
		if row.first >= 0 {
			first := d.Elements[row.first].Token.Type
			row.ClosingBlock = first == lexer.RBRACE
			if first == lexer.RBRACE || first == lexer.RPAREN || first == lexer.RBRACKET {
				level--
			}
			row.OpensBlock = d.Elements[row.last].Token.Type == lexer.LBRACE
		}
		level = max(level, 0)
		for len(branches) > 0 && level < branches[len(branches)-1].level {
			branches = branches[:len(branches)-1]
		}
		clause := -1
		if row.caseStart {
			for j := len(branches) - 1; j >= 0; j-- {
				if branches[j].level == level {
					clause = j
					break
				}
			}
		}
		extra := 0
		for j, b := range branches {
			if b.active && level >= b.level && j != clause {
				extra++
			}
		}
		row.Level = level + extra
		delta := row.delta
		if delta < 0 && row.OpensBlock {
			delta = 0
		}
		if delta > 0 {
			delta = 1
		}
		if delta < 0 {
			delta = -1
		}
		depth = max(0, depth+delta)
		if row.switchOpen && delta > 0 {
			branches = append(branches, branch{level: depth})
		}
		if clause >= 0 {
			branches[clause].active = true
		}
	}
	// § 12(15), § 18(10a): standalone comments directly before a `case` or
	// `default` label lead that label and take its level; a blank line
	// leaves them with the preceding case body.
	label := -1
	for i := len(lines) - 1; i >= 0; i-- {
		row := &lines[i]
		switch {
		case row.Blank || row.Opaque:
			label = -1
		case row.first >= 0:
			label = -1
			if row.caseStart {
				label = row.Level
			}
		case label >= 0:
			row.Level = label
		}
	}
	return lines
}

// NormalizeLineEndings changes only formatter-owned trivia, never literal data.
// Rules: rules/tooling/formatter.md — §§5,6(8),12,29(5–6).
func (d Document) NormalizeLineEndings() string {
	var out strings.Builder
	replace := strings.NewReplacer("\r\n", "\n", "\r", "\n")
	for _, e := range d.Elements {
		if e.Kind == Token {
			out.WriteString(e.Text)
		} else {
			out.WriteString(replace.Replace(e.Text))
		}
	}
	return out.String()
}
