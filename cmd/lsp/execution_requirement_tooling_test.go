package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const executionContractToolingSource = `module main

fn Inspect() bool require(task) {
    let current := Task.Current()
    return current.CancelRequested
}

fn Reserved() void require(task) {
    cancel
}

fn Needs() void {
    Task.Yield()
}

fn Work() void require(task) {
    Inspect()
    Needs()
    Reserved()
}
`

// MD-138 LSP: hover and signature help render the declared contract and the
// inferred requirements in clause spelling, marking inference, and completion
// inside a require clause offers exactly task, thread and cancellable.
// Rules: rules/tooling/lsp.md — § 13(3); rules/concurrency/cancellation.md — § 59(8).
func TestExecutionContractTooling(t *testing.T) {
	withDeepHover(t)
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	text := executionContractToolingSource
	hover := func(marker string) string {
		t.Helper()
		value, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, marker)+1))
		if !ok {
			t.Fatalf("no hover at %q", marker)
		}
		return value.Contents.Value
	}
	if contents := hover("Inspect() bool"); !strings.Contains(contents, "Execution requirements: `require(task)` (declared)") || strings.Contains(contents, "Body requires") {
		t.Fatalf("declared contract hover:\n%s", contents)
	}
	if contents := hover("Reserved() void"); !strings.Contains(contents, "Execution requirements: `require(task)` (declared)") || !strings.Contains(contents, "Body requires: `require(cancellable)` (inferred)") {
		t.Fatalf("stronger declared contract hover:\n%s", contents)
	}
	if contents := hover("Needs() void {"); !strings.Contains(contents, "Execution requirements: `require(task)` (inferred)") {
		t.Fatalf("inferred contract hover:\n%s", contents)
	}

	call := strings.Index(text, "    Inspect()") + len("    Inspect(")
	help, ok := signatureHelpForSource(uri, text, offsetPosition(text, call))
	if !ok || len(help.Signatures) != 1 || help.Signatures[0].Label != "fn Inspect() bool require(task)" {
		t.Fatalf("declared signature help: %v %+v", ok, help)
	}
	call = strings.Index(text, "    Needs()") + len("    Needs(")
	help, ok = signatureHelpForSource(uri, text, offsetPosition(text, call))
	if !ok || len(help.Signatures) != 1 || help.Signatures[0].Label != "fn Needs()" || !strings.Contains(help.Signatures[0].Documentation.Value, "`require(task)` (inferred)") {
		t.Fatalf("inferred signature help: %v %+v", ok, help)
	}

	clause := "module main\n\nfn F() void require(task, \n}\n"
	offset := strings.Index(clause, "task, ") + len("task, ")
	labels := []string{}
	for _, item := range completeSource("", clause, offset) {
		labels = append(labels, item.Label)
	}
	if strings.Join(labels, ",") != "task,thread,cancellable" {
		t.Fatalf("clause completion offers %v", labels)
	}
	if items, ok := requireClauseCompletionItems("let x := require(value + 1", len("let x := require(value + 1")); ok {
		t.Fatalf("an expression is not a require clause: %v", items)
	}
}
