package main

import (
	"fmt"
	"strings"
	"testing"
)

// Block expression tooling: hover on a completing return names the block it
// completes and states that it does not return from the function; hover on
// the opening brace lists the supplying returns; document highlight on a
// return marks the block's braces and every completing return but not a
// nested lambda's or the function's own return; and the missing-result
// diagnostic reaches the editor with help explaining that a final expression
// is not an implicit return.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(4)
//   - rules/tooling/lsp.md — "Hover", "Amendment block expressions"
//   - rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — § 8(5)
func TestBlockExpressionTooling(t *testing.T) {
	text := `module main

fn Calculate(input: int) int {
    let intermediate := {
        let f := fn(x: int) int { return x + 1 }
        if input == 0 {
            return f(1)
        }
        return input * 2
    }
    return intermediate + 2
}
`
	at := func(marker string, offset int) position {
		index := strings.Index(text, marker)
		if index < 0 {
			t.Fatalf("marker %q not found", marker)
		}
		line := strings.Count(text[:index], "\n")
		return position{Line: line, Character: index - strings.LastIndex(text[:index], "\n") - 1 + offset}
	}
	hover, ok := hoverForSource("file:///block_tooling.sec", text, at("return f(1)", 0))
	if !ok || !strings.Contains(hover.Contents.Value, "completes the block expression opened at line 4 with result `int`") || !strings.Contains(hover.Contents.Value, "does not return from the enclosing function") {
		t.Fatalf("return hover = %+v", hover)
	}
	hover, ok = hoverForSource("file:///block_tooling.sec", text, at("intermediate := {", len("intermediate := ")))
	if !ok || !strings.Contains(hover.Contents.Value, "Block expression with result `int`, supplied by explicit returns at line 7, 9") {
		t.Fatalf("brace hover = %+v", hover)
	}

	highlights := documentHighlightsForSource("file:///block_tooling.sec", text, at("return input * 2", 0))
	lines := []int{}
	for _, highlight := range highlights {
		lines = append(lines, highlight.Range.Start.Line)
	}
	// Opening brace (line 4), the two completing returns (7, 9) and the
	// closing brace (10); not the lambda's return (5) or the function's (11).
	if got := fmt.Sprint(lines); got != "[3 6 8 9]" {
		t.Fatalf("highlight lines = %s (0-based), want [3 6 8 9]", got)
	}

	missing := "module main\n\nfn F(input: int) int {\n    let x := {\n        let doubled := input * 2\n        doubled\n    }\n    return x\n}\n"
	found := false
	for _, reported := range analyze("file:///block_missing.sec", missing) {
		found = found || strings.Contains(reported.Message, "a final expression is not an implicit return") && strings.Contains(reported.Message, "Write `return")
	}
	if !found {
		t.Fatalf("missing-result help did not reach the editor: %+v", analyze("file:///block_missing.sec", missing))
	}
}
