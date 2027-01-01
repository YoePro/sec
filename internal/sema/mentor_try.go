package sema

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// missingTryHelp explains the most likely fix when a Result or Option carrier
// is used where its success value was expected: the programmer forgot try.
// It returns "" when the carrier's success type would not fit either.
//
// Rules:
//   - rules/errors/errorhandling.md — §30 "Diagnostics must act as a mentor", §12 "Naked try propagation", §15
func missingTryHelp(expected Type, actual Type, expr ast.Expression) string {
	success, family, ok := carrierSuccessType(actual)
	if !ok || expected.Kind == InvalidType || !canInitialize(expected, success, nil) {
		return ""
	}
	return carrierTryHelp(actual, success, family, expr)
}

func carrierSuccessType(actual Type) (Type, string, bool) {
	switch {
	case actual.Kind == ResultType && len(actual.TypeArgs) == 2:
		return actual.TypeArgs[0], "Result", true
	case actual.Kind == UnionType && actual.Name == "Option" && len(actual.TypeArgs) == 1:
		return actual.TypeArgs[0], "Option", true
	}
	return Type{}, "", false
}

func carrierTryHelp(actual Type, success Type, family string, expr ast.Expression) string {
	spelling := "the expression"
	if expr != nil {
		spelling = expr.String()
	}
	if family == "Option" {
		return fmt.Sprintf("%s produces %s, not %s. Write `try %s` to use the %s and propagate None, or handle absence with `try %s { None => ... }`.",
			spelling, typeDisplayName(actual), typeDisplayName(success), spelling, typeDisplayName(success), spelling)
	}
	return fmt.Sprintf("%s produces %s, not %s. Write `try %s` to use the %s and propagate or handle %s, or use match to handle Ok and Err explicitly.",
		spelling, typeDisplayName(actual), typeDisplayName(success), spelling, typeDisplayName(success), typeDisplayName(actual.TypeArgs[1]))
}

// addTypeMismatchError reports an expected/actual mismatch and adds the
// compiler-derived explicit unit candidates or missing-try explanation.
// Rules: rules/tooling/lsp.md — Unit actions; rules/types/units.md — LSP requirements;
// rules/errors/error-handling.md — Simple try propagation.
func (a *Analyzer) addTypeMismatchError(token lexer.Token, expected Type, actual Type, expr ast.Expression, format string, args ...any) {
	before := len(a.errors)
	defer func() { a.recordContractTypeMismatch(expr, expected, actual, before) }()
	if a.reportCallableRequirementErasure(token, expected, actual, expr, format, args...) || a.reportCallableCopyErasure(token, expected, actual, expr, format, args...) {
		return
	}
	if help := taskFailureMismatchHelp(expected, actual); help != "" {
		a.addErrorAtTokenWithMetadata(token, diagnostics.TaskFailureDomainMismatch, help, format, args...)
		return
	}
	// collections.md § 7.3: a slice is borrowed explicitly.
	if help := explicitSliceHelp(expected, actual, expr); help != "" {
		a.addErrorAtTokenWithMetadata(token, "", help, format, args...)
		return
	}
	if reason := a.durationConversionRejection(expected, actual, expr); reason != "" {
		a.addErrorAtTokenWithMetadata(token, diagnostics.DurationConversionInvalid, durationConversionHelp, "%s: %s", fmt.Sprintf(format, args...), reason)
		return
	}
	if suggestions := a.unitConversionAlternatives(expected, actual, expr); len(suggestions) > 0 {
		suggestion := suggestions[0]
		a.unitConversionSuggestions = append(a.unitConversionSuggestions, suggestions...)
		a.addErrorAtTokenWithMetadata(token, "",
			"convert explicitly with `"+suggestion.Replacement+"`; "+a.implicitUnitConversionRejection(expected, actual, expr),
			format, args...)
		return
	}
	// rules/types/types.md — "char": an unsuffixed integer literal never
	// shapes to char; name the two valid spellings (MD-043 §3.6).
	if literal, ok := expr.(*ast.IntegerLiteral); ok && expected.Kind == CharType && isUntypedNumericExpression(expr) {
		a.addErrorAtTokenWithMetadata(token, "", "write "+literal.Token.Lexeme+"t for a char literal, or char("+literal.Token.Lexeme+") for an explicit conversion; integer literals do not shape to char", format, args...)
		return
	}
	// MD-066 § 3(7): name the representability failure of a decimal literal
	// instead of reporting decimal against decimal.
	if expected.Kind == DecimalType && actual.Kind == DecimalType && isNumericLiteral(expr) {
		bits := decimalCoefficientBits(expected)
		a.addErrorAtTokenWithMetadata(token, "",
			fmt.Sprintf("a %s literal needs an exact value with a signed %d-bit coefficient and an int32 scale; only exact trailing zeros may move to a coarser scale, so write fewer significant digits or use decimal128", typeDisplayName(expected), bits),
			"decimal literal %s has no exact %s representation", expr.String(), typeDisplayName(expected))
		return
	}
	// MD-123 (functions.md §§ 12, 38A(8); monomorphization.md § 5): a pack
	// position's element type is opaque in the template, so the declared
	// generic contract does not establish the expected type; a concrete call
	// never repairs it. Suggest an explicitly typed leading parameter.
	if element := dereferenceType(actual); isTypePackElement(element) && !isTypePackElement(dereferenceType(expected)) {
		a.addErrorAtTokenWithMetadata(token, "",
			"The declared generic contract does not establish "+typeDisplayName(expected)+" for this pack element, and a pack may be empty; no specialization repairs that. Declare the element as an explicitly typed leading parameter, for example fn First[T, ...R](first: ref T, rest: ...ref R) ref T.",
			format, args...)
		return
	}
	// lambda-functions.md §10: name the capability when it is the only
	// difference between two function types.
	if help, capability := callableCapabilityMismatch(expected, actual); capability {
		a.addErrorAtTokenWithMetadata(token, "", help+"; keep the target at least as strong as the callable, or remove the environment mutation or consumption", format, args...)
		return
	}
	if help := missingTryHelp(expected, actual, expr); help != "" {
		a.addErrorAtTokenWithMetadata(token, "", help, format, args...)
		return
	}
	if help := referenceValueHelp(expected, actual, expr); help != "" {
		a.addErrorAtTokenWithMetadata(token, "", help, format, args...)
		return
	}
	a.addErrorAtToken(token, format, args...)
}

// numericCarrierOperandHelp explains a Result or Option operand of an
// arithmetic operator whose success type is numeric.
func numericCarrierOperandHelp(left Type, right Type, leftExpr ast.Expression, rightExpr ast.Expression) string {
	for _, operand := range []struct {
		typ  Type
		expr ast.Expression
	}{{left, leftExpr}, {right, rightExpr}} {
		if success, family, ok := carrierSuccessType(operand.typ); ok && isNumericType(success) {
			return carrierTryHelp(operand.typ, success, family, operand.expr)
		}
	}
	return ""
}
