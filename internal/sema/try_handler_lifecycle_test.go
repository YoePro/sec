package sema

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Non-continuing handlers must not close handles on the success edge, while
// repeated join commits remain invalid within each analyzed arm.
// Rules: rules/concurrency/tasks.md §§17,22; rules/concurrency/threads.md §34;
// rules/errors/errorhandling.md §§15,21–22.
func TestTryHandlerJoinLifecycle(t *testing.T) {
	for _, kind := range []string{"task", "thread"} {
		t.Run(kind, func(t *testing.T) {
			prelude := fmt.Sprintf(`module main
enum Problem error { First, Second }
fn Work() void {}
fn Fail() Result[void, Problem] { return Err(Problem.First) }
fn Maybe() Option[int] { return None }
fn Test(flag: bool) void { defer { discard flag }
    let handle := try spawn %s Work() { Err(_) => { return } }
`, kind)
			cases := []struct{ name, body, want string }{
				{"return", "try Fail() { Err(_) => { join handle\n return } }\njoin handle", ""},
				{"nested return", "try Fail() { Err(_) => { if flag { join handle\nreturn } else { join handle\nreturn } } }\njoin handle", ""},
				{"terminate", "try Fail() { Err(_) => { join handle\npanic \"failure\" } }\njoin handle", ""},
				{"separate arms", "try Fail() { Err(Problem.First) => { join handle\nreturn }\nErr(Problem.Second) => { join handle\nreturn } }\njoin handle", ""},
				{"option", "let value := try Maybe() { None => { join handle\nreturn } }\ndiscard value\njoin handle", ""},
				{"continuing handler", "try Fail() { Err(_) => { join handle } }\njoin handle", "was already joined"},
				{"double join inside handler", "try Fail() { Err(_) => { join handle\njoin handle\nreturn } }\njoin handle", "was already joined"},
				{"already joined before handler", "join handle\ntry Fail() { Err(_) => { return } }\njoin handle", "was already joined"},
				{"unresolved success", "try Fail() { Err(_) => { join handle\nreturn } }", "unresolved at scope exit"},
				{"unresolved return", "try Fail() { Err(_) => { return } }\njoin handle", "unresolved at scope exit"},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					errors := analyzeSourceRaw(t, prelude+tc.body+"\n}\n")
					if tc.want == "" {
						if len(errors) != 0 {
							t.Fatal(errors)
						}
						return
					}
					for _, err := range errors {
						if strings.Contains(err.Message, tc.want) {
							return
						}
					}
					t.Fatalf("want %q; got %v", tc.want, errors)
				})
			}
		})
	}
}

// BUG-000071's original creation-error reproduction is accepted by Sema.
// Rules: rules/concurrency/tasks.md §§17,22; rules/errors/errorhandling.md §21.
func TestJoinReturningCreationHandler(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/join_returning_try_handler.sec")
	if err != nil {
		t.Fatal(err)
	}
	if errors := analyzeSourceRaw(t, string(source)); len(errors) != 0 {
		t.Fatal(errors)
	}
}

// Every returning path owns its own lifecycle obligation. Return-value transfer,
// join and detach resolve it; borrowing and nested callables do not inherit an
// unrelated enclosing owner's exit obligation.
// Rules: rules/concurrency/tasks.md §§7,17,22,30; rules/concurrency/threads.md §34;
// rules/memory/ownership.md §17; rules/errors/errorhandling.md §§12,15,21.
func TestUnresolvedChildReturnLifecycle(t *testing.T) {
	for _, kind := range []string{"task", "thread"} {
		t.Run(kind, func(t *testing.T) {
			prelude := fmt.Sprintf(`module main
enum Problem error { First }
fn Work() void {}
fn Fail() Result[void, Problem] { return Err(Problem.First) }
fn Maybe() Option[int] { return None }
fn Test(flag: bool) void { defer { discard flag }
    let handle := try spawn %s Work() { Err(_) => { return } }
`, kind)
			for name, body := range map[string]string{
				"result handler":  "try Fail() { Err(_) => { return } }\njoin handle",
				"option handler":  "let value := try Maybe() { None => { return } }\njoin handle",
				"ordinary return": "if flag { return }\njoin handle",
			} {
				t.Run(name, func(t *testing.T) {
					errors := analyzeSourceRaw(t, prelude+body+"\n}\n")
					if len(errors) != 1 || errors[0].ID != diagnostics.UnresolvedChildLifecycle || errors[0].Help == "" || errors[0].Line != 7 {
						t.Fatal(errors)
					}
				})
			}
			valid := prelude + `let action := fn() void { return }
    action()
    join handle
}
`
			if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
				t.Fatal(errors)
			}
			owner := "Task"
			if kind == "thread" {
				owner = "Thread"
			}
			valid = fmt.Sprintf("module main\nfn Forward(handle: %s[void]) %s[void] { return handle }\nfn Borrow(handle: ref %s[void]) void { discard handle return }\n", owner, owner, owner)
			if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
				t.Fatal(errors)
			}
		})
	}
	// An implicit propagated failure must retain the pre-handler snapshot too.
	source := `module main
enum Problem error { First }
fn Work() void {}
fn Fail() Result[void, Problem] { return Err(Problem.First) }
fn Test() Result[void, Problem] {
    let handle := try spawn task Work() { Err(_) => { return Err(Problem.First) } }
    try Fail()
    join handle
    return Ok()
}
`
	if errors := analyzeSourceRaw(t, source); len(errors) != 1 || errors[0].ID != diagnostics.UnresolvedChildLifecycle {
		t.Fatal(errors)
	}
}
