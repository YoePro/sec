package formatter

import (
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
	"sec/internal/operators"
)

// formatMultilineInfixLayout lays out a let or assignment value whose infix
// chain is already broken with every operand on its own line in the canonical
// leading-operator form: the value starts on the line after the declaration
// or assignment operator, operands share one stable column two spaces past
// the continuation indentation, and each operator is right-aligned in front of
// its operand. Member and call chains already broken across lines get one
// segment per line with leading dots. Source with comments, multiline
// operands, operands sharing a line, or a parse error is left unchanged.
//
// The pass runs on the line plan before indentation is written: it writes
// only the canonical line breaks and spellings, and applyValueLayoutColumns
// gives the resulting rows their columns relative to the statement's planned
// column, so no indented text is re-indented. Statements, values, operator
// chains, member chains and comments all come from the shared CST snapshot.
//
// Rules:
//   - rules/tooling/formatter.md — § 5, § 9(13)–(15) multiline infix expressions, § 6(3) continuation indentation
//   - rules/tooling/formatter.md — § 17(6)–(7) multiline member chains
func formatMultilineInfixLayout(text string, indentationWidth int) string {
	if !strings.Contains(text, "\n") {
		return text
	}
	return runLayoutPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		replacements := []formatterReplacement{}
		for _, value := range valueLayoutPlans(text, parsed, indentationWidth) {
			replacements = append(replacements, value.replacement())
		}
		return replacements
	})
}

// applyValueLayoutColumns gives every row of a canonical multiline infix or
// member-chain value its column relative to the statement's planned column.
// Rules: rules/tooling/formatter.md — § 6(3), § 9(13)–(15), § 17(6)–(7).
func applyValueLayoutColumns(text string, parsed cst.ParsedDocument, plan linePlan) {
	for _, value := range valueLayoutPlans(text, parsed, plan.indentationWidth) {
		base := plan.column(value.statement)
		rows := make([]int, len(value.lines))
		for i, line := range value.lines {
			rows[i] = plan.row(line.offset)
			if plan.layout[rows[i]].Body.Start != line.offset {
				rows = nil
				break
			}
		}
		for i, row := range rows {
			plan.columns[row] = base + value.lines[i].relative
		}
	}
}

// valueLayoutPlan is the canonical layout of one statement value: the byte
// range it replaces and its lines, each with its current content offset, its
// canonical text and its column relative to the statement's column.
type valueLayoutPlan struct {
	statement, start, end int
	lines                 []valueLayoutLine
}

type valueLayoutLine struct {
	offset, relative int
	text             string
}

// replacement writes the value's canonical lines without indentation.
func (value valueLayoutPlan) replacement() formatterReplacement {
	var out strings.Builder
	for _, line := range value.lines {
		out.WriteString("\n" + line.text)
	}
	return formatterReplacement{start: value.start, end: value.end, text: out.String()}
}

// valueLayoutPlans finds the let and assignment values of one snapshot that
// take the multiline infix or member-chain layout.
// Rules: rules/tooling/formatter.md — § 9(13)–(15), § 17(6)–(7).
func valueLayoutPlans(text string, parsed cst.ParsedDocument, indentationWidth int) []valueLayoutPlan {
	if parsed.Parse.HasErrors || parsed.Program == nil {
		return nil
	}
	layout := valueLayout{text: text, document: parsed.Document, indentationWidth: indentationWidth}
	plans := []valueLayoutPlan{}
	covered := -1
	for index, node := range layout.document.Syntax {
		if node.Span.Start < covered || (node.Kind != "LetStatement" && node.Kind != "AssignmentStatement") {
			continue
		}
		if value, ok := layout.plan(index); ok {
			plans = append(plans, value)
			covered = value.end
		}
	}
	return plans
}

// valueLayout holds one snapshot for the multiline value layouts.
type valueLayout struct {
	text             string
	document         cst.Document
	indentationWidth int
}

// infixLayoutOperator is one binary operator of a layout chain: its token
// elements (two for `not in`) and canonical spelling.
type infixLayoutOperator struct {
	start, end int
	spelling   string
}

// tokensBetween returns the token elements strictly between two element
// indexes; comments and error elements make the result invalid.
// Rules: rules/tooling/formatter.md — § 5(2).
func (layout valueLayout) tokensBetween(after, before int) ([]int, bool) {
	tokens := []int{}
	for i := after + 1; i < before; i++ {
		switch layout.document.Elements[i].Kind {
		case cst.Token:
			tokens = append(tokens, i)
		case cst.Whitespace:
		default:
			return nil, false
		}
	}
	return tokens, true
}

// header finds the statement's `:=` or `=` token on the statement's first
// line before the value and returns the offset just past the operator.
// Rules: rules/tooling/formatter.md — § 6(3), § 6(7).
func (layout valueLayout) header(statement, value cst.SyntaxNode) (int, bool) {
	text := layout.text
	if statement.First < 0 || value.First < 0 {
		return 0, false
	}
	lineStart := strings.LastIndexByte(text[:statement.Span.Start], '\n') + 1
	for i := statement.First; i < value.First; i++ {
		element := layout.document.Elements[i]
		if element.Kind != cst.Token {
			continue
		}
		if element.Token.Type != lexer.DECLARE && element.Token.Type != lexer.ASSIGN {
			continue
		}
		if strings.ContainsAny(text[lineStart:element.Span.Start], "\n\r") {
			return 0, false
		}
		return element.Span.End, true
	}
	return 0, false
}

// valueChild returns the statement's value expression: its last syntax child.
func (layout valueLayout) valueChild(statement cst.SyntaxNode) (cst.SyntaxNode, bool) {
	if len(statement.Children) == 0 {
		return cst.SyntaxNode{}, false
	}
	return layout.document.Syntax[statement.Children[len(statement.Children)-1]], true
}

// lineEnd returns the end of the line on which the last operand starts.
func (layout valueLayout) lineEnd(from int) int {
	text := layout.text
	for from < len(text) && strings.ContainsRune(" \t\r\n", rune(text[from])) {
		from++
	}
	end := strings.IndexByte(text[from:], '\n')
	if end < 0 {
		return len(text)
	}
	return from + end
}

// hasComment reports a comment element overlapping [start, end).
func (layout valueLayout) hasComment(start, end int) bool {
	for _, element := range layout.document.Elements {
		if element.Kind == cst.Comment && element.Span.Start < end && element.Span.End > start {
			return true
		}
	}
	return false
}

// plan applies the multiline infix or member-chain layout to one statement
// node.
func (layout valueLayout) plan(index int) (valueLayoutPlan, bool) {
	statement := layout.document.Syntax[index]
	if !statement.Complete {
		return valueLayoutPlan{}, false
	}
	value, ok := layout.valueChild(statement)
	if !ok {
		return valueLayoutPlan{}, false
	}
	headerEnd, ok := layout.header(statement, value)
	if !ok || headerEnd > value.Span.Start {
		return valueLayoutPlan{}, false
	}
	plan, ok := layout.infix(value, headerEnd)
	if !ok {
		plan, ok = layout.chain(value, headerEnd)
	}
	plan.statement = statement.Span.Start
	return plan, ok
}

// infix lays out a same-precedence operator chain with leading operators.
// Rules: rules/tooling/formatter.md — § 9(13)–(15).
func (layout valueLayout) infix(value cst.SyntaxNode, headerEnd int) (valueLayoutPlan, bool) {
	text, syntax := layout.text, layout.document.Syntax
	chain := []infixLayoutOperator{}
	level := -1
	for node := value; node.Kind == "InfixExpression" && len(node.Children) == 2; {
		left, right := syntax[node.Children[0]], syntax[node.Children[1]]
		tokens, ok := layout.tokensBetween(left.Last, right.First)
		if !ok || len(tokens) == 0 {
			return valueLayoutPlan{}, false
		}
		spellings := []string{}
		for _, token := range tokens {
			spellings = append(spellings, layout.document.Elements[token].Text)
		}
		spelling := strings.Join(spellings, " ")
		candidate, known := operators.BinaryPrecedence(spelling)
		if !known || (level >= 0 && int(candidate) != level) {
			break
		}
		level = int(candidate)
		first, last := layout.document.Elements[tokens[0]], layout.document.Elements[tokens[len(tokens)-1]]
		chain = append([]infixLayoutOperator{{start: first.Span.Start, end: last.Span.End, spelling: spelling}}, chain...)
		node = left
	}
	if len(chain) == 0 || headerEnd > chain[0].start {
		return valueLayoutPlan{}, false
	}
	lastEnd := layout.lineEnd(chain[len(chain)-1].end)
	if layout.hasComment(headerEnd, lastEnd) {
		return valueLayoutPlan{}, false
	}
	boundaries := []int{headerEnd}
	for _, operator := range chain {
		boundaries = append(boundaries, operator.start, operator.end)
	}
	boundaries = append(boundaries, lastEnd)
	operands := []string{}
	contentStarts, contentEnds := []int{}, []int{}
	for i := 0; i+1 < len(boundaries); i += 2 {
		segment := text[boundaries[i]:boundaries[i+1]]
		operand := strings.TrimSpace(segment)
		if operand == "" || strings.ContainsAny(operand, "\n\r") {
			return valueLayoutPlan{}, false
		}
		leading := len(segment) - len(strings.TrimLeft(segment, " \t\r\n"))
		contentStarts = append(contentStarts, boundaries[i]+leading)
		contentEnds = append(contentEnds, boundaries[i]+leading+len(operand))
		operands = append(operands, operand)
	}
	// Every operand must already sit on its own line: the gap between two
	// consecutive operands, which holds their operator, crosses exactly one
	// line break.
	for i := range chain {
		if strings.Count(text[contentEnds[i]:contentStarts[i+1]], "\n") != 1 {
			return valueLayoutPlan{}, false
		}
	}
	// Operands share the column two spaces past the continuation level; each
	// operator is right-aligned in front of its operand and must not start
	// left of the statement.
	operandColumn := layout.indentationWidth + 2
	lines := []valueLayoutLine{{offset: contentStarts[0], relative: operandColumn, text: operands[0]}}
	for i, operator := range chain {
		padding := operandColumn - 1 - len(operator.spelling)
		if padding < 0 {
			return valueLayoutPlan{}, false
		}
		lines = append(lines, valueLayoutLine{offset: operator.start, relative: padding, text: operator.spelling + " " + operands[i+1]})
	}
	return valueLayoutPlan{start: headerEnd, end: lastEnd, lines: lines}, true
}

// chain lays out a member or call chain already broken across lines: the
// receiver moves to the continuation line after the header operator and
// every chain segment starts with its leading dot on its own line one level
// deeper. Trailing dots become leading dots, and segments that shared a line
// of an already multiline chain get their own line (§ 17(7)). A chain with a
// segment that itself spans several lines, a blank line, or comments is left
// unchanged.
//
// Rules:
//   - rules/tooling/formatter.md — § 17(6)–(7) multiline member chains, § 6(3)
func (layout valueLayout) chain(value cst.SyntaxNode, headerEnd int) (valueLayoutPlan, bool) {
	text, syntax, elements := layout.text, layout.document.Syntax, layout.document.Elements
	dots := []cst.Element{}
	for node := value; len(node.Children) > 0; {
		object := syntax[node.Children[0]]
		switch node.Kind {
		case "CallExpression":
			if object.Kind != "MemberExpression" {
				node = cst.SyntaxNode{}
				continue
			}
			node = object
			continue
		case "MemberExpression":
			dot := -1
			for i := object.Last + 1; i <= node.Last; i++ {
				if elements[i].Kind == cst.Token {
					if elements[i].Token.Type == lexer.DOT {
						dot = i
					}
					break
				}
			}
			if dot < 0 {
				return valueLayoutPlan{}, false
			}
			dots = append([]cst.Element{elements[dot]}, dots...)
			node = object
			continue
		}
		break
	}
	if len(dots) == 0 || headerEnd > dots[0].Span.Start {
		return valueLayoutPlan{}, false
	}
	lastEnd := layout.lineEnd(dots[len(dots)-1].Span.End)
	region := text[headerEnd:lastEnd]
	if layout.hasComment(headerEnd, lastEnd) || !strings.Contains(region, "\n") {
		return valueLayoutPlan{}, false
	}
	receiver := strings.TrimSpace(text[headerEnd:dots[0].Span.Start])
	if receiver == "" || strings.ContainsAny(receiver, "\n\r") {
		return valueLayoutPlan{}, false
	}
	lines := []valueLayoutLine{{offset: headerEnd + strings.Index(text[headerEnd:], receiver), relative: layout.indentationWidth, text: receiver}}
	previousContentEnd := lines[0].offset + len(receiver)
	for i, dot := range dots {
		end := lastEnd
		if i+1 < len(dots) {
			end = dots[i+1].Span.Start
		}
		rest := strings.TrimSpace(text[dot.Span.End:end])
		if rest == "" || strings.ContainsAny(rest, "\n\r") {
			return valueLayoutPlan{}, false
		}
		// At most one line break separates consecutive segments; a blank line
		// inside a chain is not a layout this pass rewrites.
		restStart := dot.Span.End + strings.Index(text[dot.Span.End:end], rest)
		if strings.Count(text[previousContentEnd:restStart], "\n") > 1 {
			return valueLayoutPlan{}, false
		}
		lines = append(lines, valueLayoutLine{offset: dot.Span.Start, relative: 2 * layout.indentationWidth, text: "." + rest})
		previousContentEnd = restStart + len(rest)
	}
	return valueLayoutPlan{start: headerEnd, end: lastEnd, lines: lines}, true
}
