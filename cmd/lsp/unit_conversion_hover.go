package main

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// unitConversionHover presents Sema's plan of an explicit unit conversion on
// its carrier type, `decimal` in `decimal<dBW>(level)`, or on the unit of
// `<dBW>(level)`. It derives no factor, reference or failure itself.
//
// Rules: rules/types/units.md — §§ 37(6), 38; rules/tooling/lsp.md — "Hover".
func unitConversionHover(text string, program *ast.Program, analyzer *sema.Analyzer, hovered lexer.Token, checks lspAnalysisChecks) (hoverResult, bool) {
	for _, expression := range astExpressionsInProgram(program) {
		if !expressionOwnsTypeToken(expression, hovered) && !unitCalleeOwnsToken(expression, hovered) {
			continue
		}
		facts, ok := analyzer.DescribeUnitConversion(expression)
		if !ok {
			continue
		}
		contents := "```sec\n" + expression.String() + "\n```"
		for _, fact := range facts {
			contents += "\n\n" + fact.Name + ": `" + fact.Value + "`"
		}
		if typ, known := analyzer.ResolvedTypeOf(expression); known {
			contents += unitDerivationHoverSuffix(analyzer, typ)
		}
		if protected, ok := tryExpressionHover(text, program, analyzer, hovered, checks); ok {
			contents += "\n\n" + protected.Contents.Value
		}
		return hoverResult{Contents: markupContent{Kind: "markdown", Value: strings.TrimSpace(contents)}, Range: tokenRange(text, hovered)}, true
	}
	return hoverResult{}, false
}

// unitCalleeOwnsToken reports a token inside the `<U>` of `<U>(value)`.
// Rules: rules/types/units.md — § 32(3).
func unitCalleeOwnsToken(expression ast.Expression, token lexer.Token) bool {
	call, ok := expression.(*ast.CallExpression)
	if !ok {
		return false
	}
	unit, ok := call.Callee.(*ast.UnitReferenceExpression)
	return ok && token.File == unit.Token.File && token.ByteStart >= unit.Token.ByteStart && token.ByteEnd <= unit.EndToken.ByteEnd
}
