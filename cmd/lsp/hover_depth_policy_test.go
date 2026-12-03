package main

import (
	"strings"
	"testing"

	"sec/internal/sema"
)

// The call-graph and effect section of a hover follows the project's
// lsp_depth (owner decision 2026-12-03): interactive shows none of it,
// standard shows a short summary with counts instead of every site, and deep
// shows everything, with repeated reasons grouped.
//
// Rules:
//   - rules/tooling/lsp.md — § 33(4a)
func TestHoverDepthPolicy(t *testing.T) {
	source := `module main

fn Pick(values: ref int[], index: uint) int {
    return values[index]
}

fn Outer(values: ref int[]) int {
    return Pick(values, 0) + Pick(values, 1)
}
`
	hoverAt := func(depth sema.AnalysisDepth, needle string) string {
		t.Helper()
		withHoverDepth(t, depth)
		offset := strings.Index(source, needle) + len("fn ")
		hover, ok := hoverForSource("", source, offsetPosition(source, offset))
		if !ok {
			t.Fatalf("missing hover at %q", needle)
		}
		return hover.Contents.Value
	}
	if interactive := hoverAt(sema.AnalysisInteractive, "fn Outer"); strings.Contains(interactive, "**Call graph**") || strings.Contains(interactive, "May panic") {
		t.Fatalf("interactive hover runs the call-graph section:\n%s", interactive)
	}
	standard := hoverAt(sema.AnalysisStandard, "fn Outer")
	if !strings.Contains(standard, "**Call graph**") || !strings.Contains(standard, "May panic: `yes`") || strings.Contains(standard, "Panic source:") || strings.Contains(standard, "Called from") {
		t.Fatalf("standard hover is not a short summary:\n%s", standard)
	}
	deep := hoverAt(sema.AnalysisDeep, "fn Pick")
	if !strings.Contains(deep, "Panic source: `may-panic-bounds`") {
		t.Fatalf("deep hover does not show every site:\n%s", deep)
	}
	for _, line := range strings.Split(deep, "\n") {
		if strings.TrimSpace(line) != "" && strings.Count(deep, line+"\n") > 1 && strings.HasPrefix(line, "Called from") {
			t.Fatalf("deep hover repeats %q:\n%s", line, deep)
		}
	}
}

// Repeated reasons collapse into one line with a count, in first-seen order.
//
// Rules:
//   - rules/tooling/lsp.md — § 33(4a)
func TestCountedLines(t *testing.T) {
	got := strings.Join(countedLines([]string{"b", "a", "b", "b", "c"}), "|")
	if got != "b (×3)|a|c" {
		t.Fatalf("countedLines = %q", got)
	}
}
