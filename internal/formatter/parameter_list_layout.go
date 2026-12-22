package formatter

import (
	"slices"
	"strings"
	"unicode/utf8"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// formatCallableParameterListLayout normalizes parser-owned function, method,
// initializer, and lambda parameter lists, plus attribute arguments whose
// layout follows ordinary calls (§16(16)), execution requirement lists
// (§16(13a)) and call argument lists (§ 17(1)–(5)) without changing their
// written order or attachment:
//
//   - a list whose first parameter starts on the line after `(` is a
//     deliberate multiline form and becomes the canonical one: one parameter
//     per line, a trailing comma, and `)` on its own line (§ 16(2), § 11(3));
//   - a mixed list whose first parameter hugs `(` becomes single-line when the
//     whole line then fits the preferred width (§ 16(1), § 3(7)), and the
//     canonical multiline form otherwise.
//
// Single-line lists that fit, lists with comments, and lists with a parameter that
// itself spans lines are left unchanged. A too-wide single-line call breaks
// only when it ends its line, lies outside every infix expression, and its
// opening and closing lines then fit (§ 10(2), § 10(10)). The pass runs on the line plan before
// indentation is written: it inserts only line breaks, the CST line layout
// owns every level, and width decisions measure the header line at its
// planned column (structural level plus continuation levels).
//
// Rules:
//   - rules/tooling/formatter.md — §4(9–13) effective preferred width
//   - rules/tooling/formatter.md — § 3(6)–(7), § 10(2), § 10(4), § 10(10), § 11(2)–(5), § 16(1)–(2), § 17(1)–(5), § 32(3), § 32(6)
func formatCallableParameterListLayout(text string, preferredLineWidth uint64, indentationWidth int) string {
	// Lay out outer headers before nested lists, then rebuild source positions.
	// Each nesting level can expose one more width decision. Never apply stale,
	// overlapping byte ranges (for example a require list inside a parameter).
	for pass, limit := 0, strings.Count(text, "(")+1; pass < limit; pass++ {
		next := formatCallableListsOnce(text, preferredLineWidth, indentationWidth)
		if next == text {
			return text
		}
		text = next
	}
	return text
}

// formatCallableListsOnce applies non-overlapping outermost list edits using
// one parser/CST snapshot; subsequent passes resolve nested width decisions.
// Rules: rules/tooling/formatter.md §§5,11,16(1–2,13a,16),29.
func formatCallableListsOnce(text string, preferredLineWidth uint64, indentationWidth int) string {
	if !strings.Contains(text, "(") {
		return text
	}
	return runLayoutPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		return callableListEdits(text, parsed, preferredLineWidth, indentationWidth)
	})
}

// callableListEdits returns the outermost callable, attribute and requirement
// list layouts of one snapshot; an edit inside another edit's range waits for
// the next round.
// Rules: rules/tooling/formatter.md §§5,11,16(1–2,13a,16),29.
func callableListEdits(text string, parsed cst.ParsedDocument, preferredLineWidth uint64, indentationWidth int) []formatterReplacement {
	document, program := parsed.Document, parsed.Program
	if hasUncertainConcreteSyntax(document) || parsed.Parse.HasErrors || program == nil {
		return nil
	}

	plan := newLinePlan(parsed, indentationWidth)
	replacements := []formatterReplacement{}
	for groupIndex, group := range document.Groups {
		opener := document.Elements[group.Open]
		// A call (or Ok(...)) argument list; attribute arguments and execution
		// requirement lists keep their own layout rules.
		kind := declarationList
		switch {
		case opener.HasRole(cst.AttributeArgumentListOpen) || opener.HasRole(cst.ExecutionRequirementListOpen) || opener.HasRole(cst.CallableParameterListOpen):
		case opener.HasRole(cst.CommaListOpen) && opener.Token.Type == lexer.LPAREN:
			kind = callList
		case opener.HasRole(cst.CommaListOpen) && opener.Token.Type == lexer.LBRACKET:
			kind = arrayList
		case opener.HasRole(cst.CommaListOpen) && opener.Token.Type == lexer.LBRACE:
			kind = bracedList
		default:
			continue
		}
		if group.Close < 0 {
			continue
		}
		if replacement, ok := parameterListLayoutReplacement(text, document, groupIndex, preferredLineWidth, plan, kind); ok {
			if text[replacement.start:replacement.end] != replacement.text {
				replacements = append(replacements, replacement)
			}
		}
	}
	outermost := []formatterReplacement{}
	for _, replacement := range replacements {
		contained := false
		for _, other := range replacements {
			if other.start < replacement.start && other.end > replacement.end {
				contained = true
				break
			}
		}
		if !contained {
			outermost = append(outermost, replacement)
		}
	}
	return outermost
}

// insideInfix reports a delimiter group owned by a syntax node that lies
// inside an infix expression: such a line breaks at its operators (§ 9(13)),
// never by splitting a call's arguments for width.
// Rules: rules/tooling/formatter.md — § 10(2), § 10(10).
func insideInfix(document cst.Document, group int) bool {
	for index, node := range document.Syntax {
		if !slices.Contains(node.Groups, group) {
			continue
		}
		for parent := index; parent >= 0; parent = document.Syntax[parent].Parent {
			if document.Syntax[parent].Kind == "InfixExpression" {
				return true
			}
		}
		return false
	}
	return false
}

// listKind selects the layout rules of one comma-separated list.
type listKind int

const (
	declarationList listKind = iota // parameters, attribute arguments, requirements
	callList                        // call and Ok(...) arguments
	arrayList                       // array literal elements
	bracedList                      // struct literal fields and set elements
)

// listEndsLine reports a list whose closing delimiter is followed on its line
// only by closing delimiters, commas, an opening brace or a comment, so the
// list is the construct that ends the line and breaking it is the syntactic
// break that resolves the line's width (§ 10(2), § 10(10)).
func listEndsLine(document cst.Document, close int) bool {
	for i := close + 1; i < len(document.Elements); i++ {
		element := document.Elements[i]
		switch element.Kind {
		case cst.Whitespace:
			if strings.ContainsAny(element.Text, "\n\r") {
				return true
			}
		case cst.Comment:
		case cst.Token:
			switch element.Token.Type {
			case lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE, lexer.COMMA, lexer.LBRACE:
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

// parameterListLayoutReplacement uses canonical header columns and real CST
// delimiters to choose a compact or multiline parameter list. Comments and
// multiline parameter values retain their layout; deliberate lists stay open.
// Rules: rules/tooling/formatter.md — §3(7),§4(9–13),§9(8),§16(1–2),§25.
func parameterListLayoutReplacement(text string, document cst.Document, groupIndex int, preferredLineWidth uint64, plan linePlan, kind listKind) (formatterReplacement, bool) {
	open, close := document.Groups[groupIndex].Open, document.Groups[groupIndex].Close
	interiorStart, interiorEnd := document.Elements[open].Span.End, document.Elements[close].Span.Start
	interior := text[interiorStart:interiorEnd]
	if strings.TrimSpace(interior) == "" {
		return formatterReplacement{}, false
	}
	// Split at top-level commas; comments keep their author's layout.
	items := []string{}
	// scalar marks an item that is one literal or name, optionally negated,
	// or a range of two such operands: a simple scalar collection element
	// that may share a row (§ 10(5)).
	scalar := []bool{}
	var operands []lexer.TokenType
	nested := false
	depth := 0
	itemStart := interiorStart
	for index := open + 1; index < close; index++ {
		element := document.Elements[index]
		if element.Kind == cst.Comment {
			return formatterReplacement{}, false
		}
		if element.Kind != cst.Token {
			continue
		}
		switch element.Token.Type {
		case lexer.LPAREN, lexer.LBRACKET, lexer.LBRACE:
			depth++
			nested = true
		case lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE:
			depth--
		case lexer.COMMA:
			if depth == 0 {
				items = append(items, text[itemStart:element.Span.Start])
				scalar = append(scalar, !nested && scalarElement(operands))
				operands, nested = operands[:0], false
				itemStart = element.Span.End
			}
		default:
			if depth == 0 {
				operands = append(operands, element.Token.Type)
			}
		}
	}
	items = append(items, text[itemStart:interiorEnd])
	scalar = append(scalar, !nested && scalarElement(operands))
	parameters := make([]string, 0, len(items))
	// blankBefore marks a parameter preceded by a blank line, which splits
	// alignment groups and is preserved (§ 9(8)).
	blankBefore := map[int]bool{}
	// rowStart marks an item that starts its own source line; packed rows
	// of simple scalar array elements keep that grouping (§ 10(5)).
	rowStart := map[int]bool{}
	allScalar := true
	for index, item := range items {
		leading := item[:len(item)-len(strings.TrimLeft(item, " \t\r\n"))]
		item = strings.TrimSpace(item)
		if item == "" {
			if index == len(items)-1 {
				continue // existing trailing comma
			}
			return formatterReplacement{}, false
		}
		if index > 0 && strings.Count(leading, "\n") >= 2 {
			blankBefore[len(parameters)] = true
		}
		if strings.Contains(leading, "\n") {
			rowStart[len(parameters)] = true
		}
		allScalar = allScalar && scalar[index]
		if strings.ContainsAny(item, "\n\r") {
			return formatterReplacement{}, false
		}
		parameters = append(parameters, item)
	}
	if len(parameters) == 0 {
		return formatterReplacement{}, false
	}

	firstBreak := strings.TrimLeft(interior, " \t")
	deliberateMultiline := strings.HasPrefix(firstBreak, "\n") || strings.HasPrefix(firstBreak, "\r")
	if !deliberateMultiline && len(blankBefore) == 0 {
		lineStart := strings.LastIndexByte(text[:interiorStart], '\n') + 1
		lineEnd := strings.IndexByte(text[interiorEnd:], '\n')
		if lineEnd < 0 {
			lineEnd = len(text)
		} else {
			lineEnd += interiorEnd
		}
		singleLine := strings.TrimLeft(text[lineStart:interiorStart], " \t")
		width := plan.column(interiorStart) + utf8.RuneCountInString(singleLine) + utf8.RuneCountInString(strings.Join(parameters, ", ")) + utf8.RuneCountInString(strings.TrimRight(text[interiorEnd:lineEnd], " \t"))
		pad := ""
		if kind == bracedList {
			pad = " " // a single-line braced literal keeps `{ x }` padding
		}
		if uint64(width+2*len(pad)) <= preferredLineWidth {
			return formatterReplacement{start: interiorStart, end: interiorEnd, text: pad + strings.Join(parameters, ", ") + pad}, true
		}
		// § 10(2), § 10(10): a call breaks for width only where that is the
		// syntactic break that resolves the line: it ends its line, lies
		// outside any infix expression, and its opening and closing lines
		// then fit.
		if kind != declarationList {
			opening := plan.column(interiorStart) + utf8.RuneCountInString(singleLine)
			closing := plan.column(interiorStart) + utf8.RuneCountInString(strings.TrimRight(text[interiorEnd:lineEnd], " \t"))
			if uint64(opening) > preferredLineWidth || uint64(closing) > preferredLineWidth || !listEndsLine(document, close) || insideInfix(document, groupIndex) {
				return formatterReplacement{}, false
			}
		}
	}
	// § 10(5): an authored multiline array of simple scalars keeps its rows.
	packed := kind == arrayList && deliberateMultiline && allScalar && len(rowStart) < len(parameters)
	var multiline strings.Builder
	multiline.WriteString("\n")
	for index, parameter := range parameters {
		if blankBefore[index] {
			multiline.WriteString("\n")
		}
		multiline.WriteString(parameter)
		// The bare `...` of a C variadic signature ends the list and is no
		// parameter (ffi.md §§ 26, 51): nothing follows it.
		if parameter != "..." {
			multiline.WriteString(",")
		}
		if !packed || index+1 == len(parameters) || rowStart[index+1] {
			multiline.WriteString("\n")
		} else {
			multiline.WriteString(" ")
		}
	}
	return formatterReplacement{start: interiorStart, end: interiorEnd, text: multiline.String()}, true
}

// scalarElement reports whether the top-level tokens of one collection element
// form a simple scalar (§ 10(5)): one literal or name, optionally negated, or
// a range between two such operands.
func scalarElement(tokens []lexer.TokenType) bool {
	operand := func(rest []lexer.TokenType) []lexer.TokenType {
		if len(rest) > 0 && rest[0] == lexer.MINUS {
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return nil
		}
		return rest[1:]
	}
	if len(tokens) == 0 || (tokens[0] == lexer.MINUS && len(tokens) == 1) {
		return false
	}
	rest := operand(tokens)
	if len(rest) == 0 {
		return true
	}
	if rest[0] != lexer.RANGE && rest[0] != lexer.RANGE_EXCLUSIVE {
		return false
	}
	rest = rest[1:]
	if len(rest) == 0 || (rest[0] == lexer.MINUS && len(rest) == 1) {
		return false
	}
	return len(operand(rest)) == 0
}
