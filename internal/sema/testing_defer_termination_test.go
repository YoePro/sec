package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Terminal testing operations cannot end the invocation whose defer is
// executing: every overload, whatever its condition or operands, nested in
// branches, loops and block expressions, and in unreachable branches.
//
// Rules:
//   - rules/tooling/testing.md — §21.5(1)-(6), (13); §43.2
func TestTerminalTestingOperationsInDeferAreRejected(t *testing.T) {
	source := `module boundary

test "direct operations" {
    defer {
        testing.Pass()
        testing.Fail("cleanup")
        testing.Skip("cleanup")
        testing.Require(true)
        testing.Require(true, "always")
        testing.RequireEqual(1, 1)
        testing.RequireEqual(1, 1, "equal")
    }
}

test "nested operations" {
    let flag := true
    defer {
        if flag {
            testing.Fail("branch")
        }
        for i in 0..2 {
            discard i
            testing.Require(false)
        }
        let value := {
            testing.Skip("block")
            return 1
        }
        discard value
        if false {
            testing.Pass()
        }
    }
}
`
	_, errs, _ := analyzeTestBoundarySource(t, source)
	want := []string{
		"testing.Pass cannot", "testing.Fail cannot", "testing.Skip cannot",
		"testing.Require cannot", "testing.Require cannot",
		"testing.RequireEqual cannot", "testing.RequireEqual cannot",
		"testing.Fail cannot", "testing.Require cannot", "testing.Skip cannot", "testing.Pass cannot",
	}
	var got []string
	for _, err := range errs {
		if err.ID != diagnostics.TerminalTestingOperationInDefer {
			continue
		}
		if !strings.HasSuffix(err.Message, "cannot terminate a test invocation from its defer body") {
			t.Errorf("message = %q", err.Message)
		}
		if !strings.Contains(err.Help, "testing.Expect") {
			t.Errorf("help = %q, want non-terminal expectation guidance", err.Help)
		}
		got = append(got, err.Message[:strings.Index(err.Message, " cannot")+len(" cannot")])
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("S1300 occurrences = %q, want %q\nall errors: %+v", got, want, errs)
	}
}

// Non-terminal operations stay legal in a test defer, terminal operations
// outside a defer keep their meaning, lambdas called from a defer keep their
// own semantics, and a testing.Run child is its own invocation whose own
// defers are restricted for the child.
//
// Rules:
//   - rules/tooling/testing.md — §21.5(5), (7), (12); §§43.2-43.3
func TestTestingDeferBoundaryKeepsLegalForms(t *testing.T) {
	source := `module boundary

fn Helper() int {
    return 1
}

test "cleanup expectation" {
    defer {
        testing.ExpectEqual(1, 2)
        testing.Expect(Helper() == 1)
        testing.Log("Cleanup continued")
        let check := fn() int {
            return 2
        }
        discard check()
    }
    testing.Pass()
}

test "child invocation" {
    discard testing.Run("child", fn() void {
        testing.Require(true)
        testing.Pass()
    })
    discard testing.Run("child defer", fn() void {
        defer {
            testing.Skip("child cleanup")
        }
        testing.Expect(true)
    })
}
`
	_, errs, _ := analyzeTestBoundarySource(t, source)
	count := 0
	for _, err := range errs {
		if err.Severity != diagnostics.SeverityError {
			continue
		}
		if err.ID == diagnostics.TerminalTestingOperationInDefer && err.Message == "testing.Skip cannot terminate a test invocation from its defer body" {
			count++
			continue
		}
		t.Errorf("unexpected error %s: %s (line %d)", err.ID, err.Message, err.Line)
	}
	if count != 1 {
		t.Fatalf("child defer S1300 count = %d, want 1; errors: %+v", count, errs)
	}
}

// The registry owns the diagnostic as a mandatory testing error.
func TestTerminalTestingOperationInDeferIsRegistered(t *testing.T) {
	def, ok := diagnostics.Lookup(diagnostics.TerminalTestingOperationInDefer)
	if !ok || def.Family != "testing" || !def.Mandatory || def.DefaultSeverity != diagnostics.SeverityError {
		t.Fatalf("registry entry = %+v, %v", def, ok)
	}
}
