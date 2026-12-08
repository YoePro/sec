package cst

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"sec/internal/ast"
	"sec/internal/ast/walk"
)

// rebaseDifference reports the first difference between a carried-forward
// document and a fresh parse of the same text (role order aside), or "".
func rebaseDifference(rebased, fresh Document) string {
	if len(rebased.Elements) != len(fresh.Elements) {
		return fmt.Sprintf("%d elements, fresh parse has %d", len(rebased.Elements), len(fresh.Elements))
	}
	for i := range rebased.Elements {
		x, y := rebased.Elements[i], fresh.Elements[i]
		x.Roles, y.Roles = slices.Sorted(slices.Values(x.Roles)), slices.Sorted(slices.Values(y.Roles))
		if !reflect.DeepEqual(x, y) {
			return fmt.Sprintf("element %d: %+v, fresh parse %+v", i, x, y)
		}
	}
	for i := range min(len(rebased.Syntax), len(fresh.Syntax)) {
		if !reflect.DeepEqual(rebased.Syntax[i], fresh.Syntax[i]) {
			return fmt.Sprintf("syntax node %d: %+v, fresh parse %+v", i, rebased.Syntax[i], fresh.Syntax[i])
		}
	}
	for i := range min(len(rebased.Groups), len(fresh.Groups)) {
		if rebased.Groups[i] != fresh.Groups[i] {
			return fmt.Sprintf("group %d: %+v, fresh parse %+v", i, rebased.Groups[i], fresh.Groups[i])
		}
	}
	for i := range min(len(rebased.Trivia), len(fresh.Trivia)) {
		if !reflect.DeepEqual(rebased.Trivia[i], fresh.Trivia[i]) {
			return fmt.Sprintf("trivia %d: %+v, fresh parse %+v", i, rebased.Trivia[i], fresh.Trivia[i])
		}
	}
	for i := range min(len(rebased.TriviaOwners), len(fresh.TriviaOwners)) {
		if rebased.TriviaOwners[i] != fresh.TriviaOwners[i] {
			return fmt.Sprintf("trivia owner of element %d: %d, fresh parse %d", i, rebased.TriviaOwners[i], fresh.TriviaOwners[i])
		}
	}
	for name, pair := range map[string][2]any{
		"groups": {rebased.Groups, fresh.Groups}, "syntax": {rebased.Syntax, fresh.Syntax},
		"trivia": {rebased.Trivia, fresh.Trivia}, "trivia owners": {rebased.TriviaOwners, fresh.TriviaOwners},
		"continuations": {rebased.ExpressionContinuations, fresh.ExpressionContinuations},
		"EOF":           {rebased.EOF, fresh.EOF},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			return fmt.Sprintf("%s: %+v, fresh parse %+v", name, pair[0], pair[1])
		}
	}
	return ""
}

// A parse carried forward through whitespace and comment-text edits equals a
// fresh parse of the new text, and its AST tokens still find their elements.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2), § 29(1).
func TestRebaseEqualsFreshParse(t *testing.T) {
	source := "fn F(a: int, b: int) int {\n    let total := a +\n        b\n    //note\n    return total\n}\n"
	cases := map[string]string{
		"reindented":           "fn F(a: int, b: int) int {\n  let total := a +\n    b\n  //note\n  return total\n}\n",
		"inserted whitespace":  "fn F( a: int, b: int ) int {\n    let total := a +\n        b\n    //note\n    return total\n}\n",
		"removed whitespace":   "fn F(a:int,b:int)int{\n    let total := a +\n        b\n    //note\n    return total\n}",
		"joined continuation":  "fn F(a: int, b: int) int {\n    let total := a + b\n    //note\n    return total\n}\n",
		"comment text":         "fn F(a: int, b: int) int {\n    let total := a +\n        b\n    // note\n    return total\n}\n",
		"ordinary /// comment": "fn F(a: int, b: int) int {\n    let total := a +\n        b\n    /// note\n    return total\n}\n",
	}
	parsed := Parse(source, "")
	for name, text := range cases {
		rebased, ok := parsed.Rebase(text)
		if !ok {
			t.Errorf("%s: rebase refused", name)
			continue
		}
		if diff := rebaseDifference(rebased.Document, Parse(text, "").Document); diff != "" {
			t.Errorf("%s: %s", name, diff)
		}
		indexes := rebased.Document.ASTIndexes()
		_ = walk.Inspect(rebased.Program, func(value any) error {
			if identifier, ok := value.(*ast.Identifier); ok {
				index, found := indexes[identifier.Token.ByteStart]
				if !found || rebased.Document.Elements[index].Text != identifier.Token.Lexeme {
					t.Errorf("%s: AST token %q does not locate its element", name, identifier.Token.Lexeme)
				}
			}
			return nil
		})
		again, ok := rebased.Rebase(source)
		if !ok {
			t.Errorf("%s: second rebase refused", name)
		} else if diff := rebaseDifference(again.Document, parsed.Document); diff != "" {
			t.Errorf("%s: rebasing back: %s", name, diff)
		}
	}
	list := "fn F(\n    a: int, // first\n    b: int // last\n) int {\n    return a\n}\n"
	withComma := "fn F(\n    a: int, // first\n    b: int, // last\n) int {\n    return a\n}\n"
	rebased, ok := Parse(list, "").Rebase(withComma)
	if !ok {
		t.Error("trailing comma: rebase refused")
	} else if diff := rebaseDifference(rebased.Document, Parse(withComma, "").Document); diff != "" {
		t.Errorf("trailing comma: %s", diff)
	}
	if len(parsed.Document.ExpressionContinuations) == 0 || len(Parse(cases["joined continuation"], "").Document.ExpressionContinuations) != 0 {
		t.Fatal("fixture does not exercise re-derived continuations")
	}
}

// Rebase refuses token, comment-class and malformed changes, so the caller
// parses instead.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2).
func TestRebaseRefusesNonWhitespaceChanges(t *testing.T) {
	source := "fn F() int {\n    // note\n    return 1\n}\n"
	parsed := Parse(source, "")
	for name, text := range map[string]string{
		"token text":              "fn F() int {\n    // note\n    return 2\n}\n",
		"inserted token":          "fn F() int {\n    // note\n    return 1 + 1\n}\n",
		"comma after a statement": "fn F() int {\n    // note\n    return 1,\n}\n",
		"comment class":           "fn F() int {\n    /** note */\n    return 1\n}\n",
		"split token":             "fn F() int {\n    // note\n    ret urn 1\n}\n",
	} {
		if _, ok := parsed.Rebase(text); ok {
			t.Errorf("%s: rebase accepted", name)
		}
	}
	if _, ok := Parse("fn F( {\n", "").Rebase("fn F(  {\n"); ok {
		t.Error("malformed parse rebased")
	}
	if Parse(source, "").Document.ASTStart(0) != 0 {
		t.Error("fresh parse ASTStart is not the element start")
	}
}
