package cst

import (
	"os"
	"testing"
)

// The snapshot accounts for every source byte, comment, trivia element and
// parser recovery event; uncertain syntax stays explicit rather than repaired.
// Rules: rules/tooling/formatter.md — §§5,12,25.
func TestParsedDocumentLosslessOwnership(t *testing.T) {
	for _, path := range []string{"../../testdata/formatter/trivia_ownership.sec", "../../testdata/formatter/lossless/balanced_invalid.sec", "../../testdata/formatter/lossless/sensitive.sec"} {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		parsed := Parse(string(source), "test.sec")
		doc := parsed.Document
		if doc.Text() != string(source) || len(doc.TriviaOwners) != len(doc.Elements) {
			t.Fatal("source coverage changed", path)
		}
		comments := map[int]int{}
		for _, attachment := range doc.Trivia {
			for _, index := range attachment.Elements {
				comments[index]++
				if doc.Elements[index].Kind != Comment {
					t.Fatal("non-comment in comment attachment")
				}
			}
		}
		for index, e := range doc.Elements {
			if e.Kind == Comment && comments[index] != 1 {
				t.Fatal("missing/duplicate comment owner", path, index)
			}
			if e.Kind == Whitespace && len(doc.Syntax) > 0 && doc.TriviaOwners[index] < 0 {
				t.Fatal("unowned whitespace", path, index)
			}
		}
		for _, recovery := range doc.Recovery {
			if recovery.Located && recovery.Span.Start > recovery.Span.End {
				t.Fatal("invalid recovery span")
			}
			if recovery.Synthetic() && recovery.Span.Start != recovery.Span.End {
				t.Fatal("missing token acquired real bytes")
			}
		}
	}
}
