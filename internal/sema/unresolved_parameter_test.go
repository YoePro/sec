package sema

import (
	"strings"
	"testing"
)

// TestUnresolvedParameterTypeIsReportedOnce keeps a parameter whose type does
// not resolve: its uses, calls of its function and other overloads add nothing.
// Rules: rules/compiler/parser_recovery.md — §§ 76.1–76.4, 82.2–82.3.
func TestUnresolvedParameterTypeIsReportedOnce(t *testing.T) {
	source := `module main

type P struct { x: int }

impl P {
    init(first: Missing) {
        discard first
        self.x = 1
    }

    fn Read(second: Missing) void {
        discard second
    }
}

fn Take(third: Missing) void {
    discard third
}

fn Take(third: Absent) void {
    discard third
}

fn main() int {
    Take(1)
    return 0
}
`
	errors := analyzeSource(t, source)
	if len(errors) != 4 {
		t.Fatalf("got %d errors, want the four type names: %v", len(errors), errors)
	}
	for _, message := range errors {
		if !strings.Contains(message.Error(), "unknown type") {
			t.Errorf("follow-on error: %s", message.Error())
		}
	}
}
