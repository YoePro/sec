package main

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// foreignOperatorEdits maps a spelling from another language to the one Sec
// spelling with the same meaning. Spellings without one, such as `<=>` and
// `>>>`, need a decision by the programmer and are absent.
// Rules: rules/foundations/operators.md — §§ 93, 111(2).
var foreignOperatorEdits = []struct{ foreign, sec string }{
	{"===", "=="}, {"!==", "!="}, {"<>", "!="}, {"&^", "& ~"},
	{"and", "&&"}, {"or", "||"}, {"mod", "%"}, {"xor", "^"}, {"shl", "<<"}, {"shr", ">>"},
}

// operatorFix is one candidate correction of a reported operator error.
type operatorFix struct {
	title  string
	edits  []textEdit
	report diagnostic
}

// operatorCodeActions offers the corrections of an operator error that has one
// clear meaning. Every candidate is analyzed again and offered only when it
// removes its error and adds none.
// Rules: rules/foundations/operators.md — § 111; rules/tooling/lsp.md — "Safe fixes".
func operatorCodeActions(uri, text string, reported []diagnostic, overlay sourceOverlay) []codeAction {
	var fixes []operatorFix
	var semantic []diagnostic
	for _, report := range reported {
		switch report.Code {
		case diagnostics.ParserInvalidExpression:
			fixes = append(fixes, foreignOperatorFixes(text, report)...)
		case diagnostics.ParserChainedComparison, diagnostics.OperatorIncompatibleOperands, diagnostics.OperatorNonComparable,
			diagnostics.OperatorNonOrderable, diagnostics.OperatorInvalidConcatOperand, diagnostics.OperatorInvalidMembership:
			semantic = append(semantic, report)
		}
	}
	if len(semantic) > 0 {
		if program := parseProgramForLSP(uri, text); program != nil {
			program, analyzer, release := cachedLSPAnalysis(uri, text, program, overlay)
			for _, expression := range astExpressionsInProgram(program) {
				infix, ok := expression.(*ast.InfixExpression)
				if !ok || infix.Token.File != "" && normalizedSourcePath(infix.Token.File) != normalizedSourcePath(pathFromURI(uri)) {
					continue
				}
				for _, report := range semantic {
					if expressionTokenWithin(text, infix, report.Range) || expressionTokenWithin(text, infix.Right, report.Range) {
						fixes = append(fixes, semanticOperatorFixes(text, analyzer, infix, report)...)
					}
				}
			}
			release()
		}
	}
	if len(fixes) == 0 {
		return nil
	}
	baseline := analyze(uri, text, overlay)
	var actions []codeAction
	offered := map[string]bool{}
	for _, fix := range fixes {
		if offered[fix.title] || !currentUnitDiagnostic(fix.report, baseline) || !unitActionValid(uri, text, overlay, baseline, fix.report, fix.edits) {
			continue
		}
		offered[fix.title] = true
		actions = append(actions, codeAction{Title: fix.title, Kind: "quickfix", Diagnostics: []diagnostic{fix.report}, Edit: workspaceEdit{Changes: map[string][]textEdit{uri: fix.edits}}})
	}
	return actions
}

// foreignOperatorFixes rewrites `a === b`, `a and b` and `not a`. The report is
// anchored at the first token that Sec could not read, which for a symbol lies
// inside the spelling.
// Rules: rules/foundations/operators.md — §§ 93, 111.
func foreignOperatorFixes(text string, report diagnostic) []operatorFix {
	at := lineCharToOffset(text, report.Range.Start.Line, report.Range.Start.Character)
	if at < 0 || at >= len(text) {
		return nil
	}
	replace := func(start int, foreign, sec string) []operatorFix {
		return []operatorFix{{title: "Replace `" + foreign + "` with `" + strings.TrimSpace(sec) + "`", report: report,
			edits: []textEdit{{Range: offsetsRange(text, start, start+len(foreign)), NewText: sec}}}}
	}
	if rest := text[at:]; strings.HasPrefix(rest, "not ") {
		return []operatorFix{{title: "Replace `not` with `!`", report: report, edits: []textEdit{{Range: offsetsRange(text, at, at+len(rest)-len(strings.TrimLeft(rest[4:], " "))), NewText: "!"}}}}
	}
	for _, candidate := range foreignOperatorEdits {
		for start := at; start >= 0 && start > at-len(candidate.foreign); start-- {
			if strings.HasPrefix(text[start:], candidate.foreign) {
				return replace(start, candidate.foreign, candidate.sec)
			}
		}
	}
	return nil
}

// semanticOperatorFixes builds the candidates for one typed operator.
// Rules: rules/foundations/operators.md — §§ 109, 111.
func semanticOperatorFixes(text string, analyzer *sema.Analyzer, infix *ast.InfixExpression, report diagnostic) []operatorFix {
	left, leftStart, leftEnd, leftOK := simpleOperand(text, infix.Left)
	right, rightStart, rightEnd, rightOK := simpleOperand(text, infix.Right)
	leftType, _ := analyzer.ResolvedTypeOf(infix.Left)
	rightType, _ := analyzer.ResolvedTypeOf(infix.Right)
	replace := func(title string, start, end int, replacement string) operatorFix {
		return operatorFix{title: title, report: report, edits: []textEdit{{Range: offsetsRange(text, start, end), NewText: replacement}}}
	}
	switch report.Code {
	case diagnostics.ParserChainedComparison:
		// `a < b < c`: the shared operand is repeated, so it must be a plain
		// name or literal whose second evaluation changes nothing.
		inner, ok := infix.Left.(*ast.InfixExpression)
		if !ok || !orderedOperator(inner.Operator) || !orderedOperator(infix.Operator) {
			return nil
		}
		if middle, _, end, simple := simpleOperand(text, inner.Right); simple {
			return []operatorFix{replace("Split into two comparisons joined by `&&`", end, end, " && "+middle)}
		}
	case diagnostics.OperatorInvalidConcatOperand:
		var fixes []operatorFix
		anchor := leftmostExpressionToken(infix)
		start := lineCharToOffset(text, tokenRange(text, anchor).Start.Line, tokenRange(text, anchor).Start.Character)
		for _, side := range []struct {
			typ  sema.Type
			name string
			end  int
			ok   bool
		}{{rightType, right, rightEnd, rightOK}, {leftType, left, leftEnd, leftOK}} {
			if !side.ok || side.typ.Kind == sema.StringType || side.typ.Kind == sema.CharType || side.typ.Kind == sema.RuneType {
				continue
			}
			member := textEdit{Range: offsetsRange(text, side.end, side.end), NewText: ".ToString()"}
			try := textEdit{Range: offsetsRange(text, start, start), NewText: "try "}
			fixes = append(fixes,
				operatorFix{title: "Write `try` and `" + side.name + ".ToString()`", report: report, edits: []textEdit{try, member}},
				operatorFix{title: "Write `" + side.name + ".ToString()`", report: report, edits: []textEdit{member}})
		}
		return fixes
	case diagnostics.OperatorInvalidMembership:
		if leftOK && rightOK {
			call, title := right+".Contains("+left+")", "Call `"+right+".Contains(...)`"
			if infix.Operator == "not in" {
				call = "!" + call
			}
			return []operatorFix{replace(title, leftStart, rightEnd, call)}
		}
	default:
		var fixes []operatorFix
		for _, side := range []struct {
			typ, other sema.Type
			name       string
			start, end int
			ok         bool
		}{{rightType, leftType, right, rightStart, rightEnd, rightOK}, {leftType, rightType, left, leftStart, leftEnd, leftOK}} {
			switch {
			case !side.ok:
			case side.name == "0" && side.other.Kind == sema.RuneType:
				fixes = append(fixes, replace("Write rune zero `0r`", side.start, side.end, "0r"))
			case side.name == "0" && side.other.Kind == sema.CharType:
				fixes = append(fixes, replace("Write char zero `0t`", side.start, side.end, "0t"))
			case side.typ.Kind == side.other.Kind && (side.typ.Kind == sema.IntType || side.typ.Kind == sema.UintType) &&
				!side.typ.Named && !side.other.Named && side.typ.Unit == "" && side.other.Unit == "" && sema.IntegerTypeContains(side.other, side.typ):
				// Only the direction that keeps every value has one meaning.
				target := lspTypeName(side.other)
				fixes = append(fixes, replace("Convert to the wider type: `"+target+"("+side.name+")`", side.start, side.end, target+"("+side.name+")"))
			}
		}
		return fixes
	}
	return nil
}

func orderedOperator(operator string) bool {
	return operator == "<" || operator == "<=" || operator == ">" || operator == ">="
}

// simpleOperand returns the exact source of a name, a member path or a literal
// on one line. Other operands may have effects or closing tokens of their own.
// Rules: rules/foundations/operators.md — § 111(2).
func simpleOperand(text string, expression ast.Expression) (string, int, int, bool) {
	last := lexer.Token{}
	for current := expression; ; {
		switch node := current.(type) {
		case *ast.Identifier, *ast.IntegerLiteral:
			if last.Line == 0 {
				last = leftmostExpressionToken(node)
			}
			first := tokenRange(text, leftmostExpressionToken(node))
			end := tokenRange(text, last)
			from, to := lineCharToOffset(text, first.Start.Line, first.Start.Character), lineCharToOffset(text, end.End.Line, end.End.Character)
			if from < 0 || to <= from || strings.ContainsAny(text[from:to], "\r\n") {
				return "", 0, 0, false
			}
			return text[from:to], from, to, true
		case *ast.MemberExpression:
			if node.Property == nil {
				return "", 0, 0, false
			}
			if last.Line == 0 {
				last = node.Property.Token
			}
			current = node.Object
		default:
			return "", 0, 0, false
		}
	}
}
