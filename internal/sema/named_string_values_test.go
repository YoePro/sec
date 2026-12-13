package sema

import (
	"testing"

	"sec/internal/ast"
)

// A named string over builtin string (also through a chained name) is a
// string value: Sema resolves its equality and order like builtin string,
// records len(...) of it and publishes the identity-only conversions both
// ways. A constrained named string keeps its checked conversion.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 6, 12;
// rules/types/types.md — §§ 22.1, 26.
func TestNamedStringIsStringValue(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, `module main

type Label string

type Tag Label

type Role string in ["admin", "user"]

fn Same(a: Tag, b: Tag) bool {
    return a == b && !(a < b)
}

fn Count(a: Label) uint {
    return len(a)
}

fn Wrap(text: string) Label {
    return Label(text)
}

fn Plain(tag: Tag) string {
    return string(tag)
}

fn Pick() Role {
    return Role("admin")
}
`)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	kinds := map[ResolvedOperatorKind]int{}
	for _, resolved := range analyzer.resolvedOperators {
		kinds[resolved.Kind]++
	}
	if kinds[ResolvedStringCompareEQ] != 1 || kinds[ResolvedStringCompareLT] != 1 {
		t.Fatalf("named string comparisons = %v", kinds)
	}
	if len(analyzer.stringLengthCalls) != 1 {
		t.Fatalf("len(named string) calls = %d", len(analyzer.stringLengthCalls))
	}
	conversions := map[string]bool{}
	for call, plan := range analyzer.resolvedNamedConversions {
		if callee, ok := call.Callee.(*ast.Identifier); ok {
			conversions[callee.Value] = IsStringValueType(plan.SourceType) && IsStringValueType(plan.TargetType)
		}
	}
	if !conversions["Label"] || !conversions["string"] {
		t.Fatalf("named string conversions = %v", conversions)
	}
	if _, constrained := conversions["Role"]; constrained {
		t.Fatal("a constrained named string must keep its checked conversion")
	}
	label := Type{Name: "Label", Kind: StringType, Named: true, Declared: true, NamedBase: &Type{Name: "string", Kind: StringType}}
	if !IsStringValueType(label) || IsStringValueType(Type{Name: "StringView", Kind: StringType}) {
		t.Fatal("IsStringValueType must follow the declared base to builtin string only")
	}
}
