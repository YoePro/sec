package main

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// operatorHover presents an operator the parser confirmed with the description
// Sema recorded for it. Ordinary identifiers named x and the `in` of a loop
// match no operator expression and get no such hover.
//
// Rules:
//   - rules/tooling/lsp.md — "Hover"
//   - rules/foundations/operators.md — § 110
func operatorHover(text string, program *ast.Program, analyzer *sema.Analyzer, source []lexer.Token, hovered lexer.Token) (hoverResult, bool) {
	for _, expression := range astExpressionsInProgram(program) {
		tokens := expressionOperatorTokens(expression, source)
		if !containsSourceToken(tokens, hovered) {
			continue
		}
		if description, ok := analyzer.DescribeOperator(expression); ok {
			return operatorHoverResult(text, tokens, description, operatorNote(analyzer, expression)), true
		}
		return hoverResult{}, false
	}
	if hovered.Lexeme != "is" && !strings.HasSuffix(hovered.Lexeme, "=") && hovered.Type != lexer.INCREMENT && hovered.Type != lexer.DECREMENT {
		return hoverResult{}, false
	}
	var result hoverResult
	found := false
	ast.Visit(program, func(node any) bool {
		if condition, ok := node.(*ast.IfStatement); ok && !found && condition.OptionBinding != nil && sameSourceToken(condition.OptionBinding.IsToken, hovered) {
			if description, known := analyzer.DescribeOperator(condition); known {
				result, found = operatorHoverResult(text, []lexer.Token{hovered}, description, ""), true
			}
			return false
		}
		stmt, ok := node.(*ast.AssignmentStatement)
		if found || !ok {
			return !found
		}
		alias := stmt.PostfixAlias.Lexeme != ""
		if alias && !sameSourceToken(stmt.PostfixAlias, hovered) || !alias && (stmt.Operator != hovered.Lexeme || !operatorBetween(hovered, stmt)) {
			return true
		}
		if description, ok := analyzer.DescribeOperator(stmt); ok {
			note := ""
			if alias {
				note = "`" + hovered.Lexeme + "` is the statement-only alias of `" + stmt.Operator + " 1`."
			}
			result, found = operatorHoverResult(text, []lexer.Token{hovered}, description, note), true
		}
		return !found
	})
	return result, found
}

// expressionOperatorTokens returns the source tokens of the operator that an
// expression node owns; `not in` and `is not` own two.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §§ 10, 10.1
func expressionOperatorTokens(expression ast.Expression, source []lexer.Token) []lexer.Token {
	switch node := expression.(type) {
	case *ast.PrefixExpression:
		return []lexer.Token{node.Token}
	case *ast.InfixExpression:
		if node.Operator == "not in" {
			return withFollowingToken(node.Token, lexer.IN, source)
		}
		return []lexer.Token{node.Token}
	case *ast.StateTestExpression:
		if node.Negated {
			return withFollowingToken(node.Token, lexer.IDENT, source)
		}
		return []lexer.Token{node.Token}
	case *ast.MatchExpression:
		if node.OptionAbsenceTest && node.OptionAbsenceNegated {
			return withFollowingToken(node.Token, lexer.IDENT, source)
		}
		if node.OptionAbsenceTest {
			return []lexer.Token{node.Token}
		}
	}
	return nil
}

// withFollowingToken adds the second word of a two-word operator.
// Rules: rules/foundations/lexical_structure.md — §§ 10, 10.1.
func withFollowingToken(first lexer.Token, second lexer.TokenType, source []lexer.Token) []lexer.Token {
	for index, token := range source {
		if sameSourceToken(token, first) && index+1 < len(source) && (source[index+1].Type == second || source[index+1].Lexeme == "not") {
			return []lexer.Token{first, source[index+1]}
		}
	}
	return []lexer.Token{first}
}

func containsSourceToken(tokens []lexer.Token, wanted lexer.Token) bool {
	for _, token := range tokens {
		if sameSourceToken(token, wanted) {
			return true
		}
	}
	return false
}

// operatorNote adds what the types alone do not show: the unit of a computed
// quantity.
// Rules: rules/foundations/operators.md — §§ 30, 110(1); rules/types/units.md — § 27.
func operatorNote(analyzer *sema.Analyzer, expression ast.Expression) string {
	infix, ok := expression.(*ast.InfixExpression)
	if !ok {
		return ""
	}
	if plan, converted := analyzer.UnitConversionPlanOf(infix.Right); converted {
		return fmt.Sprintf("The right operand is first converted from `<%s>` to `<%s>` (factor %s).", plan.Source.Source, plan.Target.Source, plan.Factor.RatString())
	}
	return ""
}

func operatorHoverResult(text string, tokens []lexer.Token, description sema.OperatorDescription, note string) hoverResult {
	span := tokenRange(text, tokens[0])
	for _, token := range tokens[1:] {
		span = rangeContaining(span, tokenRange(text, token))
	}
	return hoverResult{Contents: markupContent{Kind: "markdown", Value: operatorHoverContents(description, note)}, Range: span}
}

// operatorHoverContents renders the recorded facts and nothing else.
//
// Rules:
//   - rules/tooling/lsp.md — "Hover"
//   - rules/foundations/operators.md — § 110
func operatorHoverContents(description sema.OperatorDescription, note string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "### `operator %s`", description.Operator)
	if description.Name != "" {
		fmt.Fprintf(&out, "\n\n%s%s.", strings.ToUpper(description.Name[:1]), description.Name[1:])
	}
	var types []string
	add := func(label string, typ *sema.Type) {
		if typ != nil {
			types = append(types, label+": `"+lspTypeName(*typ)+"`")
		}
	}
	if description.Right == nil {
		add("Operand", description.Left)
	} else {
		add("Left operand", description.Left)
		add("Right operand", description.Right)
	}
	add("Computed in", description.Common)
	add("Result", description.Result)
	out.WriteString("\n\n" + strings.Join(types, "  \n"))
	if note != "" {
		out.WriteString("\n\n" + note)
	}
	out.WriteString("\n\nEvaluation: " + description.Evaluation + "  \nFailure: " + operatorFailureText(description))
	if description.Precedence != "" {
		fmt.Fprintf(&out, "  \nPrecedence: %s, %s", strings.ReplaceAll(description.Precedence, "-", " "), strings.ReplaceAll(string(description.Associativity), "-", " "))
	}
	return out.String()
}

// operatorFailureText words the failure class of § 94.
// Rules: rules/foundations/operators.md — §§ 94, 99, 110.
func operatorFailureText(description sema.OperatorDescription) string {
	text := "none"
	switch {
	case description.Class == sema.OperatorRuntimeCheck && description.ProvenSafe:
		text = "none; the operands are proven safe"
	case description.Class == sema.OperatorRuntimeCheck, description.Class == sema.OperatorMaterializes:
		text = "checked at run time (" + description.Failure + "); panics without `try`"
	case description.Class == sema.OperatorShortCircuits:
		text = "none; short-circuits"
	}
	if description.Contracts {
		text += "; the result is also checked against the contracts of its type"
	}
	return text
}
