package sema

import (
	"strings"

	"sec/internal/ast"
)

const (
	ResolvedStringCompareEQ ResolvedOperatorKind = "string-compare-eq"
	ResolvedStringCompareNE ResolvedOperatorKind = "string-compare-ne"
	// Ordinal order over Unicode scalar sequences (operators.md § 61).
	ResolvedStringCompareLT ResolvedOperatorKind = "string-compare-lt"
	ResolvedStringCompareLE ResolvedOperatorKind = "string-compare-le"
	ResolvedStringCompareGT ResolvedOperatorKind = "string-compare-gt"
	ResolvedStringCompareGE ResolvedOperatorKind = "string-compare-ge"
)

// resolvedStringEquality records eager, non-fallible, non-allocating ordinal
// content equality and order over builtin or named string operands after
// Sema has validated the source expression (a named string compares its
// base content; nominal identity was checked by the operator's typing).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 12;
// rules/foundations/operators.md — § 61, "Evaluation order".
func resolvedStringEquality(operator string, left, right, result Type) (ResolvedOperator, bool) {
	if result.Kind != BoolType || !IsStringValueType(left) || !IsStringValueType(right) {
		return ResolvedOperator{}, false
	}
	kind := ResolvedStringCompareEQ
	switch operator {
	case "==":
	case "!=":
		kind = ResolvedStringCompareNE
	case "<":
		kind = ResolvedStringCompareLT
	case "<=":
		kind = ResolvedStringCompareLE
	case ">":
		kind = ResolvedStringCompareGT
	case ">=":
		kind = ResolvedStringCompareGE
	default:
		return ResolvedOperator{}, false
	}
	return ResolvedOperator{Kind: kind, LeftType: left, RightType: &right, ResultType: result, FailureBehavior: OperatorDoesNotFail}, true
}

// ResolvedStringOperation names a trusted core string method whose canonical
// read-only behavior is one P23 string operation (package23.md §§ 12-13).
type ResolvedStringOperation string

const (
	ResolvedStringOperationCompare    ResolvedStringOperation = "compare"
	ResolvedStringOperationStartsWith ResolvedStringOperation = "starts-with"
	ResolvedStringOperationEndsWith   ResolvedStringOperation = "ends-with"
	ResolvedStringOperationContains   ResolvedStringOperation = "contains"
	// IndexOf(value), IndexOf(value, start) and LastIndexOf(value) return
	// Option[uint] rune positions (package23.md §§ 13-14).
	ResolvedStringOperationIndexOf     ResolvedStringOperation = "index-of"
	ResolvedStringOperationIndexOfFrom ResolvedStringOperation = "index-of-from"
	ResolvedStringOperationLastIndexOf ResolvedStringOperation = "last-index-of"
)

// ResolvedStringOperationOf reports the P23 operation of a call whose
// resolved target is the loader-proven core `string.Compare`, `StartsWith`,
// `EndsWith`, `Contains`, `IndexOf` or `LastIndexOf` over one builtin string
// argument (IndexOf may add one uint start). The selection
// reads the resolved callee identity, never the call's spelling.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 12-13, 30.
func (a *Analyzer) ResolvedStringOperationOf(call *ast.CallExpression) (ResolvedStringOperation, bool) {
	if a == nil || call == nil {
		return "", false
	}
	fact, ok := a.resolvedCalls[call]
	function := fact.Function
	if !ok || function.Module != "core" || function.ImplTarget != "string" || function.Static ||
		len(function.GenericParameters) != 0 || len(function.Parameters) < 1 || len(function.Parameters) > 2 ||
		!a.isTrustedCoreSourceToken(function.Token) {
		return "", false
	}
	if parameter := function.Parameters[0].Type; parameter.Kind != StringType || parameter.Name != "string" {
		return "", false
	}
	operation, result, name := ResolvedStringOperation(""), function.ReturnType, function.Name
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[dot+1:]
	}
	if len(function.Parameters) == 2 {
		start := function.Parameters[1].Type
		if name != "IndexOf" || start.Kind != UintType || start.Name != "uint" {
			return "", false
		}
		return ResolvedStringOperationIndexOfFrom, isOptionOfUint(result)
	}
	switch name {
	case "IndexOf":
		return ResolvedStringOperationIndexOf, isOptionOfUint(result)
	case "LastIndexOf":
		return ResolvedStringOperationLastIndexOf, isOptionOfUint(result)
	case "Compare":
		operation = ResolvedStringOperationCompare
		if result.Kind != IntType || result.Name != "int" {
			return "", false
		}
		return operation, true
	case "StartsWith":
		operation = ResolvedStringOperationStartsWith
	case "EndsWith":
		operation = ResolvedStringOperationEndsWith
	case "Contains":
		operation = ResolvedStringOperationContains
	default:
		return "", false
	}
	return operation, result.Kind == BoolType
}

// isOptionOfUint reports the compiler-known Option[uint] result of the core
// rune-position searches.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 13.
func isOptionOfUint(typ Type) bool {
	return isOptionType(typ) && len(typ.TypeArgs) == 1 && typ.TypeArgs[0].Kind == UintType && typ.TypeArgs[0].Name == "uint"
}

// IsStringValueType reports builtin string or a named string type whose
// declared chain ends at builtin string: nominal identity and contracts have
// no physical bits, so a named string value is the base descriptor (layout.md
// § 18; types.md §§ 22.1, 26).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 6-7.
func IsStringValueType(t Type) bool {
	for depth := 0; depth < 64; depth++ {
		if t.Kind != StringType {
			return false
		}
		if t.Name == "string" && !t.Named && !t.Declared {
			return true
		}
		if t.NamedBase == nil {
			return false
		}
		t = *t.NamedBase
	}
	return false
}
