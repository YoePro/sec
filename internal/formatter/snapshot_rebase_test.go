package formatter

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"sec/internal/cst"
)

// Every snapshot the formatter carries forward through a pass's whitespace
// edits, instead of parsing the pass's output, equals a fresh parse of that
// output: elements with their roles, groups, syntax, trivia, owners and
// continuations. It runs over every formatter fixture, default and compact
// with indentation 2.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2), § 29(1).
func TestCarriedSnapshotsEqualFreshParse(t *testing.T) {
	paths, err := filepath.Glob("../../testdata/formatter/*.sec")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no formatter fixtures: %v", err)
	}
	var mu sync.Mutex
	observed := 0
	observeRebase = func(text string, rebased cst.ParsedDocument) {
		fresh := cst.Parse(text, "").Document
		mu.Lock()
		defer mu.Unlock()
		observed++
		if diff := carriedSnapshotDifference(rebased.Document, fresh); diff != "" {
			t.Errorf("carried snapshot differs from a fresh parse: %s\n%s", diff, text)
		}
	}
	defer func() { observeRebase = nil }()
	for _, path := range paths {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, options := range []Options{{}, {IndentationWidth: 2, VerticalStyle: VerticalCompact}} {
			// A unique suffix keeps cached snapshots of earlier runs out.
			Format(Source{Text: string(source) + "\n// " + path + strings.Repeat(" x", options.IndentationWidth) + "\n"}, options)
		}
	}
	if observed < len(paths) {
		t.Fatalf("only %d snapshots were carried forward over %d fixtures", observed, len(paths))
	}
}

func carriedSnapshotDifference(rebased, fresh cst.Document) string {
	if len(rebased.Elements) != len(fresh.Elements) {
		return "element count"
	}
	for i := range rebased.Elements {
		x, y := rebased.Elements[i], fresh.Elements[i]
		x.Roles, y.Roles = slices.Sorted(slices.Values(x.Roles)), slices.Sorted(slices.Values(y.Roles))
		if !reflect.DeepEqual(x, y) {
			return "element " + x.Text
		}
	}
	for name, pair := range map[string][2]any{
		"groups": {rebased.Groups, fresh.Groups}, "syntax": {rebased.Syntax, fresh.Syntax},
		"trivia": {rebased.Trivia, fresh.Trivia}, "trivia owners": {rebased.TriviaOwners, fresh.TriviaOwners},
		"continuations": {rebased.ExpressionContinuations, fresh.ExpressionContinuations}, "EOF": {rebased.EOF, fresh.EOF},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			return name
		}
	}
	return ""
}
