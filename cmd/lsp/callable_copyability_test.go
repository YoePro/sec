package main

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestCallableCopyPolicyTooling checks that @noCopy is offered on a named
// function type, shown with the type, and that an erased copy restriction is
// reported as its own diagnostic.
// Rules: rules/declarations/lambda-functions.md — § 48; rules/foundations/attributes.md — §§ 50–53;
// rules/tooling/lsp.md — Hover, Completion, Diagnostics.
func TestCallableCopyPolicyTooling(t *testing.T) {
	const marked = "module main\n\n@no|\ntype Action mut fn() int\n"
	offset := strings.Index(marked, "|")
	items, ok := attributeCompletionItems(strings.Replace(marked, "|", "", 1), offset)
	if got := completionLabels(items); !ok || !strings.Contains(","+got+",", ",noCopy,") {
		t.Errorf("completions = %s", got)
	}

	const source = "module main\n\n@noCopy\ntype Action mut fn() int\n\ntype Plain mut fn() int\n\nfn Execute(action: ref mut Action) int {\n    return action()\n}\n\nfn Erase(-> action: Action) int {\n    let p := Plain(<-action)\n    return 0\n}\n"
	const uri = "file:///callable_copy.sec"
	hover, ok := hoverForSource(uri, source, offsetPosition(source, strings.Index(source, "ref mut Action")+len("ref mut ")))
	if !ok || !strings.Contains(hover.Contents.Value, "@noCopy") || !strings.Contains(hover.Contents.Value, "May be moved but not copied") {
		t.Errorf("hover = %+v, %v", hover, ok)
	}
	found := 0
	for _, reported := range analyze(uri, source) {
		if reported.Code == diagnostics.CallableCopyErasure {
			found++
		}
	}
	if found != 1 {
		t.Errorf("%d copy erasure diagnostics, want 1", found)
	}
}
