package sema

import (
	"strings"
	"testing"
)

const callableRequirementPrelude = `module main

fn NeedsTask() void {
    Task.Yield()
}

fn Free() void {
}

fn Declared() void require(task) {
}

fn Cancels() void {
    cancel
}

fn Physical() bool {
    return Thread.Current().CancelRequested
}

`

func callableRequirementErrors(t *testing.T, body string) string {
	t.Helper()
	joined := ""
	for _, err := range analyzeSourceRaw(t, callableRequirementPrelude+body+"\nfn main() int {\n    return 0\n}\n") {
		joined += err.Error() + "\n"
	}
	return joined
}

// Function types carry a normalized requirement set: clauses on function
// types resolve, the identity ignores order and the implied cancellable, and
// distinct sets are distinct types (T02, T40).
// Rules: rules/concurrency/cancellation.md — § 24A(7); rules/types/types.md — § 33(7).
func TestCallableRequirementIdentity(t *testing.T) {
	task := Type{Kind: FunctionType, FunctionReturnType: &Type{Kind: VoidType}, FunctionRequirements: []string{"task"}}
	thread := Type{Kind: FunctionType, FunctionReturnType: &Type{Kind: VoidType}, FunctionRequirements: []string{"thread"}}
	plain := Type{Kind: FunctionType, FunctionReturnType: &Type{Kind: VoidType}, FunctionRequirements: []string{}}
	if !sameFunctionType(task, task) || sameFunctionType(task, thread) || sameFunctionType(task, plain) {
		t.Fatal("requirement sets must be part of function type identity")
	}
	if canonicalTypeIdentity(task) == canonicalTypeIdentity(plain) || !strings.Contains(typeDisplayName(task), "require(task)") {
		t.Fatalf("identity/display: %q %q", canonicalTypeIdentity(task), typeDisplayName(task))
	}
	pending := Type{Kind: FunctionType, FunctionReturnType: &Type{Kind: VoidType}, FunctionRequirementBody: "callable-body|x"}
	if canonicalTypeIdentity(pending) == canonicalTypeIdentity(plain) {
		t.Fatal("an unresolved inferred contract must never be the proven empty set")
	}
	if joined := callableRequirementErrors(t, `fn Use(job: fn() bool require(thread, task)) fn() bool require(task, thread, cancellable) {
    return job
}
`); joined != "" {
		t.Fatalf("order and implied cancellable must not change identity:\n%s", joined)
	}
}

// Assignment and conversion: D implies S, decided from the portable
// contract (§ 6(3) matrix), with inferred sources checked once resolved; a
// requirement-bearing callable never erases to a plain fn type, also for a
// known closed target and inside a task; storage in structs and arguments
// keeps the contract; capability and requirement are independent (T18-T21,
// T26-T27, T37).
// Rules: rules/concurrency/cancellation.md — § 24A(7)-(8); MD-138 § 6.
func TestCallableRequirementCompatibility(t *testing.T) {
	valid := `type Holder struct {
    Work: fn() void require(task),
}

fn Accept(work: fn() void require(task)) void { defer { discard work }
}

fn Valid() void require(task) {
    let inferred := NeedsTask
    let typed: fn() void require(task) := NeedsTask
    let fromInferred: fn() void require(task) := inferred
    let none: fn() void := Free
    let stronger: fn() void require(task) := Free
    let cancellableToTask: fn() void require(task) := Cancels
    let threadToBoth: fn() bool require(task, thread) := Physical
    let declared: fn() void require(task) := Declared
    let lambda: fn() void require(task) := fn() void {
        Task.Yield()
    }
    let holder := Holder { Work: NeedsTask }
    Accept(NeedsTask)
    Accept(inferred)
    discard none
    discard stronger
    discard cancellableToTask
    discard threadToBoth
    discard declared
    discard lambda
    discard holder
    discard typed
    discard fromInferred
}
`
	if joined := callableRequirementErrors(t, valid); joined != "" {
		t.Fatalf("compatible conversions rejected:\n%s", joined)
	}
	for name, tc := range map[string]struct{ body, want string }{
		"task to none":           {"fn Bad() void {\n    let erased: fn() void := NeedsTask\n    discard erased\n}\n", "cannot use NeedsTask, which requires require(task), as fn() void"},
		"inside a task":          {"fn Bad() void require(task) {\n    let erased: fn() void := NeedsTask\n    discard erased\n}\n", "cannot use NeedsTask, which requires require(task), as fn() void"},
		"through a binding":      {"fn Bad() void {\n    let inferred := NeedsTask\n    let erased: fn() void := inferred\n    discard erased\n}\n", "cannot use inferred, which requires require(task), as fn() void"},
		"task to cancellable":    {"fn Bad() void {\n    let weaker: fn() void require(cancellable) := NeedsTask\n    discard weaker\n}\n", "as fn() void require(cancellable)"},
		"thread to task":         {"fn Bad() void {\n    let other: fn() bool require(task) := Physical\n    discard other\n}\n", "cannot use Physical, which requires require(thread), as fn() bool require(task)"},
		"declared to none":       {"fn Bad() void {\n    let erased: fn() void := Declared\n    discard erased\n}\n", "cannot initialize fn() void with fn() void require(task)"},
		"struct field":           {"type Plain struct {\n    Work: fn() void,\n}\n\nfn Bad() void {\n    let holder := Plain { Work: NeedsTask }\n    discard holder\n}\n", "cannot use NeedsTask, which requires require(task), as fn() void"},
		"argument":               {"fn Take(work: fn() void) void {\n}\n\nfn Bad() void {\n    Take(NeedsTask)\n}\n", "cannot use NeedsTask, which requires require(task), as fn() void"},
		"lambda erasure":         {"fn Bad() void {\n    let erased: fn() void := fn() void {\n        Task.Yield()\n    }\n    discard erased\n}\n", "which requires require(task), as fn() void"},
		"capability independent": {"fn Bad() void {\n    let wrong: fn() void require(task) := Physical\n    discard wrong\n}\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			joined := callableRequirementErrors(t, tc.body)
			if joined == "" || tc.want != "" && !strings.Contains(joined, tc.want) {
				t.Fatalf("missing %q in:\n%s", tc.want, joined)
			}
		})
	}
}

// Invoking through a callable type with a declared contract requires that
// contract in the current context (§ 6(5)): a wrapper invoking a
// require(task) parameter needs a task and main calling it is rejected.
// Rules: rules/concurrency/cancellation.md — § 24A(4); MD-138 § 6(5).
func TestDeclaredCallableTypeInvocationRequiresContract(t *testing.T) {
	joined := ""
	for _, err := range analyzeSourceRaw(t, "module main\n\nfn Wrapper(work: fn() void require(task)) void {\n    work()\n}\n\nfn Free() void {\n}\n\nfn main() int {\n    Wrapper(Free)\n    return 0\n}\n") {
		joined += err.Error() + "\n"
	}
	if !strings.Contains(joined, "call requires a current logical task context because Wrapper uses the call through fn() void require(task)") {
		t.Fatalf("invocation through a declared contract must require it:\n%s", joined)
	}
}
