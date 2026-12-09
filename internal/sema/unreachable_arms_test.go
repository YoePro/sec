package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// An arm or case that an earlier one of the same construct already covers
// is the mandatory S3003 control-flow.unreachable-arm error: an enum match
// arm whose underlying value an earlier arm covers, a repeated concrete
// Err(...) arm, and a switch case value inside an earlier range case. The
// later arm is reported with its own identity, not S3001.
// Rules: rules/tooling/diagnostics.md — §§ 21(6), 24(1); rules/control-flow/flowcontrol_match.md.
func TestUnreachableArmIsS3003(t *testing.T) {
	cases := []struct{ name, source, message string }{
		{"enum underlying value", `module main

enum Level int { Low = 1, Same = 1, High = 2 }

fn Name(level: Level) int {
    return match level {
        Level.Low => 1
        Level.Same => 2
        Level.High => 3
    }
}
`, "unreachable enum match arm"},
		{"repeated concrete Err arm", `module main

enum ReadError error { Missing, Denied }

fn Read() Result[int, ReadError] {
    return Err(ReadError.Missing)
}

fn Handle() int {
    return match Read() {
        Ok(value) => value
        Err(ReadError.Missing) => 1
        Err(ReadError.Missing) => 2
        Err(ReadError.Denied) => 3
    }
}
`, "is already covered by an earlier arm"},
		{"switch range covers value", `module main

fn Classify(value: int) int {
    switch value {
    case 1..10:
        return 1
    case 5:
        return 2
    default:
        return 0
    }
}
`, "already covered by previous case"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, test.source)
			found := false
			for _, err := range errors {
				if strings.Contains(err.Message, test.message) {
					found = true
					if err.ID != diagnostics.UnreachableArm || err.Severity != diagnostics.SeverityError {
						t.Fatalf("%s reported as %s/%s", err.Message, err.ID, err.Severity)
					}
				}
			}
			if !found {
				t.Fatalf("no unreachable-arm error in %v", errors)
			}
		})
	}
	if entry, ok := diagnostics.Lookup(diagnostics.UnreachableArm); !ok || entry.Name != "control-flow.unreachable-arm" || !entry.Mandatory {
		t.Fatalf("registry entry %+v", entry)
	}
	if _, ok := diagnostics.Explain(diagnostics.UnreachableArm); !ok {
		t.Fatal("S3003 has no explanation")
	}
}
