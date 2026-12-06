package parser

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// `=` written where a bool condition is required produces exactly one S3201
// diagnostic in every condition context, with help that does not suggest
// `==`, and parsing recovers to the following code.
// Rules: rules/compiler/diagnostics.md — § 23; rules/compiler/parser_recovery.md — § 7.3.
func TestAssignmentInConditionContexts(t *testing.T) {
	cases := []struct{ name, body, construct string }{
		{"if", "    if ready = true {\n        A()\n    }\n", "if"},
		{"parenthesized if", "    if (ready = true) {\n        A()\n    }\n", "if"},
		{"if operand", "    if Check(ready) && (ready = true) {\n        A()\n    }\n", "if"},
		{"else if", "    if ready {\n        A()\n    } else if ready = true {\n        A()\n    }\n", "if"},
		{"while", "    while ready = true {\n        break\n    }\n", "while"},
		{"assert", "    assert ready = true\n", "assert"},
		{"assert with message", "    assert ready = true, \"must be ready\"\n", "assert"},
		{"match guard", "    match value {\n        _ where ready = true => A()\n        _ => A()\n    }\n", "match guard"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\n\nfn F(value: int) void {\n    let mut ready: bool := false\n" + tc.body + "    A()\n}\n"
			result := New(lexer.New(source)).Parse()
			found := 0
			for _, d := range result.Diagnostics {
				if d.ID != diagnostics.AssignmentInCondition {
					continue
				}
				found++
				if !strings.Contains(d.Message, "assignment in "+tc.construct+" condition") {
					t.Errorf("message %q does not name %s", d.Message, tc.construct)
				}
				if d.Help == "" || strings.Contains(d.Help, "==") {
					t.Errorf("help must explain without suggesting ==: %q", d.Help)
				}
				if d.Primary.Type != lexer.ASSIGN {
					t.Errorf("primary token %v, want =", d.Primary.Type)
				}
			}
			if found != 1 {
				t.Fatalf("want one S3201, got %d: %+v", found, result.Diagnostics)
			}
			if result.Fatal {
				t.Fatalf("assignment in condition must recover: %+v", result.Diagnostics)
			}
		})
	}
	entry, ok := diagnostics.Lookup(diagnostics.AssignmentInCondition)
	if !ok || entry.Name != "control-flow.assignment-in-condition" || entry.Family != "control-flow" || !entry.Mandatory {
		t.Fatalf("registry entry: %+v %v", entry, ok)
	}
}
