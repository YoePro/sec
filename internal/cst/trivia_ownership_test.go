package cst

import (
	"os"
	"testing"

	"sec/internal/ast"
)

// Real comments have one parser-owned placement even when inline and trailing
// block comments occur together; blank lines separate detached headings.
// Rules: rules/tooling/formatter.md — §§5,9(8),12(9a).
func TestParserOwnedTriviaPlacement(t *testing.T) {
	source, err := os.ReadFile("../../testdata/formatter/trivia_ownership.sec")
	if err != nil {
		t.Fatal(err)
	}
	doc := Parse(string(source), "").Document
	want := map[string]ast.CommentPlacement{"/* inline */": ast.CommentInline, "/* trailing */": ast.CommentTrailing, "// detached": ast.CommentDetached, "// attached": ast.CommentLeading}
	seen := map[string]bool{}
	for _, group := range doc.Trivia {
		for _, index := range group.Elements {
			text := doc.Elements[index].Text
			if placement, ok := want[text]; ok {
				if group.Placement != placement {
					t.Errorf("%s: %s, want %s", text, group.Placement, placement)
				}
				seen[text] = true
			}
		}
	}
	if len(seen) != len(want) {
		t.Fatal("lost real comment", seen)
	}
}
