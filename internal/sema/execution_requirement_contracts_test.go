package sema

import (
	"strings"
	"testing"
)

func executionContractErrors(t *testing.T, source string) string {
	t.Helper()
	joined := ""
	for _, err := range analyzeSourceRaw(t, source) {
		joined += err.Error() + "\n"
	}
	return joined
}

// MD-138 explicit contracts on body-bearing functions, methods and lambdas:
// a sufficient or stronger declaration is valid; the inference vocabulary is
// Task.Current/Task.Yield -> task, Thread.Current -> thread, cancel ->
// cancellable, normalized with task implying cancellable (T11-T14, T16).
// Rules: rules/concurrency/cancellation.md — § 24A(1)-(5).
func TestExplicitExecutionContractsAccepted(t *testing.T) {
	source := `module main

type Worker struct {}

impl Worker {
    fn Step() void require(task) {
        Task.Yield()
    }
}

fn Inspect() bool require(task) {
    let current := Task.Current()
    return current.CancelRequested
}

fn Both() void require(task) {
    let current := Task.Current()
    discard current
    cancel
}

fn Cancels() void require(cancellable) {
    cancel
}

fn Physical() bool require(thread) {
    return Thread.Current().CancelRequested
}

fn ReservedForTasks() void require(task) {
}

fn Calls() void require(task) {
    Cancels()
    Both()
}

fn Holder() void {
    let work := fn() void require(task) {
        Task.Yield()
    }
    discard work
}

fn main() int {
    return 0
}
`
	if joined := executionContractErrors(t, source); joined != "" {
		t.Fatalf("sufficient and stronger contracts must be valid:\n%s", joined)
	}
}

// An insufficient declaration is diagnosed at the clause with the first
// originating operation or callee and the missing entry; the declaration is
// never strengthened (T11-T13 inference, T17).
// Rules: rules/concurrency/cancellation.md — § 24A(4)-(5).
func TestInsufficientExecutionContractsRejected(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"cancellable needs task":   {"fn Invalid() void require(cancellable) {\n    let current := Task.Current()\n    discard current\n}\n", "Invalid declares require(cancellable), which does not establish task needed by Task.Current() at"},
		"thread does not cancel":   {"fn Invalid() void require(thread) {\n    cancel\n}\n", "Invalid declares require(thread), which does not establish cancellable needed by cancel at"},
		"cancellable lacks thread": {"fn Invalid() bool require(cancellable) {\n    return Thread.Current().CancelRequested\n}\n", "Invalid declares require(cancellable), which does not establish thread needed by Thread.Current() at"},
		"transitive callee":        {"fn Needs() void {\n    Task.Yield()\n}\n\nfn Invalid() void require(thread) {\n    Needs()\n}\n", "Invalid declares require(thread), which does not establish cancellable needed by the call to Needs at"},
		"declared callee":          {"fn Needs() void require(task) {\n}\n\nfn Invalid() void require(cancellable) {\n    Needs()\n}\n", "Invalid declares require(cancellable), which does not establish task needed by the call to Needs at"},
		"lambda":                   {"fn Holder() void {\n    let work := fn() void require(cancellable) {\n        Task.Yield()\n    }\n    discard work\n}\n", "lambda declares require(cancellable), which does not establish task needed by Task.Yield() at"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := executionContractErrors(t, "module main\n\n"+tc.body+"\nfn main() int {\n    return 0\n}\n")
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("missing %q in:\n%s", tc.want, joined)
			}
		})
	}
}

// The declared contract is the public one: a stronger declaration is still
// checked at its callers, so main calling a require(task) function that needs
// no context is rejected; a context-free entry never gets an invented root
// task (T16, § 24A(6)).
// Rules: rules/concurrency/cancellation.md — § 24A(5)-(6).
func TestDeclaredExecutionContractCheckedAtCallers(t *testing.T) {
	joined := executionContractErrors(t, "module main\n\nfn ReservedForTasks() void require(task) {\n}\n\nfn main() int {\n    ReservedForTasks()\n    return 0\n}\n")
	if !strings.Contains(joined, "call requires a current logical task context because ReservedForTasks uses the require(task) contract of ReservedForTasks") {
		t.Fatalf("stronger contract must be checked at the caller:\n%s", joined)
	}
	if joined := executionContractErrors(t, "module main\n\nfn Work() void require(task) {\n    Task.Yield()\n}\n\nfn main() int {\n    let job := try spawn Work() {\n        Err(_) => {\n            return 1\n        }\n    }\n    await job\n    return 0\n}\n"); joined != "" {
		t.Fatalf("a spawned task satisfies require(task):\n%s", joined)
	}
	joined = executionContractErrors(t, "module main\n\ninterface Worker {\n    fn Work() void require(task)\n}\n\nfn main() int {\n    return 0\n}\n")
	if !strings.Contains(joined, "compiler capability unavailable: explicit execution requirements on this declaration form") {
		t.Fatalf("interface-member clauses stay a named capability boundary:\n%s", joined)
	}
}
