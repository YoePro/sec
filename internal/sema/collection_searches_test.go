package sema

import (
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// Contains, IndexOf and Remove on a list search with the element's own
// equality; an element type without equality is rejected.
//
// Rules:
//   - rules/collections/collections.md — §§ 13.7–13.9
//   - rules/foundations/operators.md — "Array and slice membership", § 51(5)
func TestListSearchFacts(t *testing.T) {
	analyzer := NewAnalyzer()
	program := parseTestingRunProgram(t, `module main

fn Use(values: ref mut list[string]) uint {
    if values.Contains("a") || values.Remove("b") { return 0 }
    match values.IndexOf("c") {
        Some(index) => { return index }
        None => { return 1 }
    }
}
`)
	if errors := analyzer.Analyze(program); len(errors) != 0 {
		t.Fatalf("errors = %v", errors)
	}
	methods := map[string]bool{}
	walkASTValue(reflect.ValueOf(program), func(node any) {
		call, ok := node.(*ast.CallExpression)
		if !ok {
			return
		}
		search, found := analyzer.ResolvedCollectionSearchOf(call)
		if !found {
			return
		}
		if _, equality := analyzer.ResolvedMembershipEqualityOf(search.Membership); !equality {
			t.Errorf("%s has no element equality", search.Method)
		}
		methods[search.Method] = true
	})
	if len(methods) != 3 {
		t.Fatalf("searches = %v", methods)
	}

	errors := analyzeSourceRaw(t, `module main

fn Use(rows: ref list[list[int]], row: list[int]) bool {
    return rows.Contains(row)
}
`)
	if len(errors) != 1 || errors[0].ID != diagnostics.OperatorInvalidMembership || !strings.Contains(errors[0].Message, "not equality-comparable") {
		t.Fatalf("errors = %v", errors)
	}
}
