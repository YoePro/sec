package formatter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The line plan alone decides indentation: in formatted output every line
// that is not a multiline-literal continuation starts exactly at the column
// the plan of that output assigns to its row (structural level, continuation
// levels, multiline infix/member-chain columns and block-comment star lines).
// No pass after the one indentation emission moves a line.
// Rules: rules/tooling/formatter.md — §§ 5, 6, 8, 9(13)–(15), 12(8), 29.
func TestLinePlanOwnsEveryIndentation(t *testing.T) {
	paths, err := filepath.Glob("../../testdata/formatter/*.sec")
	if err != nil || len(paths) < 8 {
		t.Fatalf("fixtures: %v (%d)", err, len(paths))
	}
	paths = append(paths, "../../testdata/formatter/expression_continuations.expected.sec")
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, options := range []Options{{}, {IndentationWidth: 2, VerticalStyle: VerticalCompact}, {IndentationWidth: 6}} {
			result := Format(Source{Text: string(data)}, options)
			if result.Malformed {
				continue
			}
			text := strings.TrimSuffix(result.Text, "\n")
			parsed := parseSnapshot(text)
			if parsed.Malformed {
				continue
			}
			plan := newLinePlan(parsed, options.indentationWidth())
			applyValueLayoutColumns(text, parsed, plan)
			applyBlockCommentColumns(text, parsed, plan)
			for row, line := range plan.layout {
				if line.Blank || line.Opaque {
					continue
				}
				if got, want := line.Body.Start-line.Span.Start, plan.rowColumn(row); got != want {
					t.Errorf("%s %+v line %d: indentation %d, plan %d: %q", path, options, row+1, got, want, text[line.Span.Start:line.Span.End])
					break
				}
			}
		}
	}
}
