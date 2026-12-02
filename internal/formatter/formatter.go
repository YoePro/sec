// Package formatter provides the canonical, reusable Sec source formatter.
package formatter

import (
	"fmt"
	"strings"
	"unicode"

	"sec/internal/ast"
	"sec/internal/cst"
	"sec/internal/lexer"
)

type Options struct {
	// Fix enables the opt-in Language Corrections layer (`language_corrections`).
	// Ordinary formatting, including current CLI and LSP entry points, leaves it
	// disabled.
	Fix bool
	// IndentationWidth is `indentation_width`: 2, 4, or 6 spaces. Zero selects
	// the default of 4.
	IndentationWidth int
	// VerticalStyle is `vertical_style`; empty selects structured.
	VerticalStyle VerticalStyle
	// MaxAlignmentPadding is `max_alignment_padding` in spaces. Zero selects
	// the default of four indentation widths (§ 4(14)).
	MaxAlignmentPadding int
	// LineWidth is the resolved preferred width; zero selects 120. Project
	// configuration resolves adaptive widths before calling the formatter.
	LineWidth uint64
}

// VerticalStyle selects whether optional structural blank lines are emitted.
//
// Rules:
//   - rules/tooling/formatter.md — § 4(6)–(7), § 7(3)–(4)
type VerticalStyle string

const (
	VerticalStructured VerticalStyle = "structured"
	VerticalCompact    VerticalStyle = "compact"
)

// DefaultOptions returns the default project formatting configuration of
// format_version = 1.
//
// Rules:
//   - rules/tooling/formatter.md — § 4(1)–(5)
func DefaultOptions() Options {
	return Options{IndentationWidth: 4, VerticalStyle: VerticalStructured}
}

// ValidateOptions rejects configuration values outside the canonical
// format_version = 1 domains.
//
// Rules:
//   - rules/tooling/formatter.md — § 4(6)–(8)
func ValidateOptions(options Options) error {
	switch options.IndentationWidth {
	case 0, 2, 4, 6:
	default:
		return fmt.Errorf("indentation_width must be 2, 4, or 6 spaces, got %d", options.IndentationWidth)
	}
	switch options.VerticalStyle {
	case "", VerticalStructured, VerticalCompact:
	default:
		return fmt.Errorf("vertical_style must be \"structured\" or \"compact\", got %q", options.VerticalStyle)
	}
	if options.MaxAlignmentPadding < 0 {
		return fmt.Errorf("max_alignment_padding must be a positive number of spaces, got %d", options.MaxAlignmentPadding)
	}
	return nil
}

// indentationWidth returns the effective indentation width; values outside
// the canonical domain fall back to the default.
func (options Options) indentationWidth() int {
	switch options.IndentationWidth {
	case 2, 4, 6:
		return options.IndentationWidth
	default:
		return 4
	}
}

// maximumAlignmentPadding is the project's `max_alignment_padding`, or four
// indentation widths when it is not set (§ 4(14), MD-098).
func (options Options) maximumAlignmentPadding() int {
	if options.MaxAlignmentPadding > 0 {
		return options.MaxAlignmentPadding
	}
	return 4 * options.indentationWidth()
}

// compact reports the compact vertical style.
func (options Options) compact() bool {
	return options.VerticalStyle == VerticalCompact
}

// lineWidth returns the effective preferred width without limiting source data.
// Rules: rules/tooling/formatter.md — §4(9–13),§10.
func (options Options) lineWidth() uint64 {
	if options.LineWidth == 0 {
		return 120
	}
	return options.LineWidth
}

type Source struct{ Text string }
type Result struct {
	Text      string
	Comments  []ast.CommentAttachment
	Malformed bool
}

// Format returns canonical source together with parser-owned comment
// attachments whose positions describe the formatted output.
//
// Rules:
//   - rules/tooling/formatter.md — "Comment attachment"
//   - rules/tooling/formatter.md — Appendix A.5 "Build lossless syntax and trivia support"
//   - rules/memory/ownership.md — §34 "Formatter and LSP requirements"
func Format(source Source, options Options) Result {
	original := cst.Parse(source.Text, "")
	preserve := func() Result {
		return Result{Text: source.Text, Comments: append([]ast.CommentAttachment(nil), original.Program.Comments...), Malformed: true}
	}
	if original.Malformed && (!options.Fix || hasUncertainConcreteSyntax(original.Document)) {
		return preserve()
	}
	text := format(source.Text, options)
	parsed := cst.Parse(text, "")
	if parsed.Malformed {
		if original.Malformed && options.Fix {
			return correctSafeSiblings(source, options, original)
		}
		return preserve()
	}
	// Source-sensitive token contents are program data, even when trivia and
	// import order change. Compare a multiset because syntactic import sorting
	// legitimately moves whole string tokens.
	if !options.Fix && !sameLiteralData(original.Document, parsed.Document) {
		return preserve()
	}
	// Valid ownership syntax is never a style correction. Malformed legacy
	// forms remain subject to the explicitly defined correction rules.
	if !original.Malformed && !sameOwnershipMarkers(original.Document, parsed.Document) {
		return preserve()
	}
	if original.Malformed {
		ordinary := options
		ordinary.Fix = false
		text = format(text, ordinary)
		parsed = cst.Parse(text, "")
		if parsed.Malformed || (!options.Fix && !sameLiteralData(original.Document, parsed.Document)) {
			return preserve()
		}
	}
	return Result{Text: text, Comments: append([]ast.CommentAttachment(nil), parsed.Program.Comments...)}
}

// sameOwnershipMarkers protects the ordered semantic move/consume tokens in
// valid source, independently of spacing roles and style corrections. Comments
// and literal contents are not operators. This is a preservation gate, not
// ownership inference; parser/CST roles still own canonical whitespace.
// Rules: rules/memory/ownership.md §34; rules/tooling/formatter.md §§21(1–9),29(2),31(8).
func sameOwnershipMarkers(before, after cst.Document) bool {
	markers := func(document cst.Document) []lexer.TokenType {
		var result []lexer.TokenType
		for _, element := range document.Elements {
			if element.Kind != cst.Token {
				continue
			}
			switch element.Token.Type {
			case lexer.MOVE_DECLARE, lexer.MOVE_ASSIGN, lexer.CONSUME_ARROW:
				result = append(result, element.Token.Type)
			}
		}
		return result
	}
	first, second := markers(before), markers(after)
	if len(first) != len(second) {
		return false
	}
	for i, token := range first {
		if second[i] != token {
			return false
		}
	}
	return true
}

// sameLiteralData protects exact source-sensitive token spelling; arbitrary
// whitespace normalization never owns bytes inside a literal.
// Rules: rules/tooling/formatter.md — §§5,6(8),24(5),29(5–6).
func sameLiteralData(before, after cst.Document) bool {
	counts := func(document cst.Document) map[string]int {
		result := map[string]int{}
		for _, element := range document.Elements {
			if element.Kind != cst.Token {
				continue
			}
			switch element.Token.Type {
			case lexer.STRING, lexer.RAW_STRING, lexer.CHAR, lexer.INTERPSTRING:
				result[string(element.Token.Type)+"\x00"+element.Text]++
			}
		}
		return result
	}
	first, second := counts(before), counts(after)
	if len(first) != len(second) {
		return false
	}
	for key, n := range first {
		if second[key] != n {
			return false
		}
	}
	return true
}

// hasUncertainConcreteSyntax implements the first conservative malformed-
// source boundary from the lossless CST: lexical errors and unmatched or
// incomplete real delimiters protect the complete document byte-for-byte.
// Balanced parser errors remain protected by ParsedDocument.Protected; only
// grammar-proven siblings or explicitly defined corrections may be rewritten.
//
// Rules:
//   - rules/tooling/formatter.md — §25 "Malformed and incomplete source"
func hasUncertainConcreteSyntax(document cst.Document) bool {
	if len(document.Diagnostics) > 0 || len(document.UnmatchedClosers) > 0 {
		return true
	}
	for _, group := range document.Groups {
		if group.Close < 0 {
			return true
		}
	}
	return false
}

func format(text string, options Options) string {
	text = strings.TrimPrefix(text, "\uFEFF")
	// rules/foundations/lexical_structure.md §2 "Line endings": the formatter
	// writes LF line endings; no formatter configuration currently selects
	// another convention, so CRLF and bare CR input are normalized to LF.
	normal := cst.Build(text, "").NormalizeLineEndings()
	if options.Fix {
		normal = fixMissingListSeparators(normal)
		normal = fixRedundantNestedParentheses(normal)
		normal = fixRedundantControlConditionParentheses(normal)
		normal = fixStateTestBadPractice(normal)
		normal = fixLegacyAssignedNamedType(normal)
		normal = fixLegacyTargetDirective(normal)
	}
	normal = formatModuleStatic(normal)
	normal = formatHardwareDeclarations(normal)
	normal = formatImportRegion(normal, options.compact())
	normal = formatStructuralBlockLayout(normal)
	normal = formatPropertyAccessorLayout(normal)
	normal = formatVerticalSpacing(normal, options.compact())
	normal = formatCSTTokenSpacing(normal)
	normal = formatCSTBlockComments(normal)
	parsedLayout := cst.Parse(normal, "")
	layout := parsedLayout.Document.LineLayout()
	out := make([]string, 0, len(layout))
	blank, lastOpensBlock := false, false
	for _, row := range layout {
		if row.Opaque {
			out = append(out, normal[row.Span.Start:row.Span.End])
			lastOpensBlock = row.OpensBlock
			continue
		}
		if row.Blank {
			if len(out) > 0 {
				blank = true
			}
			continue
		}
		body := normal[row.Body.Start:row.Body.End]
		if options.Fix {
			body = normalizeReversedTypeDeclaration(body)
			body = normalizeFunc(body)
		}
		if blank && (lastOpensBlock || row.ClosingBlock) {
			blank = false
		}
		if blank && len(out) > 0 {
			out = append(out, "")
			blank = false
		}
		out = append(out, strings.Repeat(" ", row.Level*options.indentationWidth())+body)
		lastOpensBlock = row.OpensBlock
	}
	hadFinal := strings.HasSuffix(normal, "\n")

	// rules/tooling/formatter.md, Alignment groups and General trailing-comment
	// alignment. Run after indentation so CLI and LSP observe identical visual
	// columns and comment text never participates in structural indentation.
	out = alignDeclarationTrailingComments(out, options.indentationWidth(), options.maximumAlignmentPadding())
	result := strings.Join(out, "\n")
	result = formatExecutableBlocks(result, options.indentationWidth())
	result = formatCallableParameterListLayout(result, options.lineWidth(), options.indentationWidth())
	result = formatCSTRoles(result, options.maximumAlignmentPadding())
	result = formatMultilineInfixLayout(result, options.indentationWidth())
	result = formatExpressionContinuations(result, options.indentationWidth())
	// The role pass may widen field, register, and named-type columns; align
	// trailing comments again against those final columns so a second
	// formatting pass is a fixed point (rules/tooling/formatter.md §29).
	result = strings.Join(alignDeclarationTrailingComments(strings.Split(result, "\n"), options.indentationWidth(), options.maximumAlignmentPadding()), "\n")
	result = formatCSTBlockComments(result)
	result = formatCSTLineComments(result)
	if hadFinal || result != "" {
		result += "\n"
	}
	return result
}

func leadingSpaces(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

func normalizeReversedTypeDeclaration(line string) string {
	for _, kind := range []string{"struct", "union"} {
		prefix := "type " + kind + " "
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		name, rest := leadingIdentifier(line[len(prefix):])
		if name != "" && (rest == "" || strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, "{")) {
			return "type " + name + " " + kind + rest
		}
	}

	const registerPrefix = "type register "
	if strings.HasPrefix(line, registerPrefix) {
		name, rest := leadingIdentifier(line[len(registerPrefix):])
		if name != "" && strings.HasPrefix(rest, "[") {
			return "type " + name + " register" + rest
		}
	}
	return line
}

func leadingIdentifier(text string) (string, string) {
	end := 0
	for index, r := range text {
		if r != '_' && !unicode.IsLetter(r) && (index == 0 || !unicode.IsDigit(r)) {
			break
		}
		end = index + len(string(r))
	}
	if end == 0 {
		return "", text
	}
	return text[:end], text[end:]
}

func normalizeFunc(line string) string {
	if !strings.HasPrefix(line, "func ") {
		return line
	}
	open := strings.Index(line, "(")
	if open < 0 || !ident(strings.TrimSpace(line[5:open])) {
		return line
	}
	close := matchingParen(line, open)
	if close < 0 || !strings.Contains(line[close+1:], "{") {
		return line
	}
	return "fn " + line[5:]
}
func ident(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}
	return true
}

func matchingParen(s string, open int) int {
	depth, angle := 0, 0
	literals := literalEnds(s)
	for index := 0; index < len(s); index++ {
		if end, ok := literals[index]; ok {
			index = end - 1
			continue
		}
		if index < open {
			continue
		}
		i := index - open
		switch s[index] {
		case '<':
			angle++
		case '>':
			if angle > 0 {
				angle--
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && angle == 0 {
				return open + i
			}
		}
	}
	return -1
}
func split(s string) []string {
	parts := []string{}
	start, paren, bracket, brace, angle := 0, 0, 0, 0, 0
	literals := literalEnds(s)
	unterminated := false
	for i := 0; i < len(s); i++ {
		if end, ok := literals[i]; ok {
			if end >= len(s) && !literalClosed(s[i:end]) {
				unterminated = true
			}
			i = end - 1
			continue
		}
		switch s[i] {
		case '(':
			paren++
		case ')':
			paren--
		case '[':
			bracket++
		case ']':
			bracket--
		case '{':
			brace++
		case '}':
			brace--
		case '<':
			angle++
		case '>':
			if angle > 0 {
				angle--
			}
		case ',':
			if paren == 0 && bracket == 0 && brace == 0 && angle == 0 {
				if p := strings.TrimSpace(s[start:i]); p != "" {
					parts = append(parts, p)
				}
				start = i + 1
			}
		}
	}
	if unterminated || paren != 0 || bracket != 0 || brace != 0 || angle != 0 {
		return nil
	}
	if p := strings.TrimSpace(s[start:]); p != "" {
		parts = append(parts, p)
	}
	return parts
}

// correctSafeSiblings applies enabled corrections only to complete top-level
// productions proven disjoint from all uncertain bytes. The result stays
// Malformed while any original error remains; CLI replacement still requires a
// complete valid result. No uncertain source is repaired speculatively.
// Rules: rules/tooling/formatter.md — §§25(2–5),26(4–10),28.
func correctSafeSiblings(source Source, options Options, original cst.ParsedDocument) Result {
	// This explicitly defined legacy production has its own local AST proof;
	// an unrelated malformed sibling cannot turn it into a speculative edit.
	// Rules: rules/tooling/formatter.md — §27(33–35).
	text := fixLegacyAssignedNamedType(source.Text)
	original = cst.Parse(text, "")
	spans := original.Document.SafeStatementSpans(original.Program)
	for i := len(spans) - 1; i >= 0; i-- {
		span := spans[i]
		candidate := format(text[span.Start:span.End], options)
		parsed := cst.Parse(candidate, "")
		if parsed.Malformed {
			continue
		}
		candidate = strings.TrimSuffix(candidate, "\n")
		text = text[:span.Start] + candidate + text[span.End:]
	}
	parsed := cst.Parse(text, "")
	return Result{Text: text, Comments: append([]ast.CommentAttachment(nil), parsed.Program.Comments...), Malformed: true}
}
