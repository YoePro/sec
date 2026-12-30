package sema

import (
	"strings"
	"testing"
)

// Inside free, every way in which Sec code can end an owned field is an error
// at the operation, whether it is written there, in a helper or handed to
// another callable: a callable ends only what it takes as a consuming
// parameter. A borrow releases nothing, and a foreign function proves nothing.
//
// Rules:
//   - rules/memory/destruction.md — §§ 15.4(3)–(7), 15.5
//   - rules/platform/ffi.md — § 58.4
func TestFieldReleaseInsideFree(t *testing.T) {
	const prelude = `module main
type Res struct { id: int }
fn Log(n: int) void { discard n }
impl Res { free { Log(self.id) }
    fn Touch() void { self.id = 0 } }
type U union { None, Some(Res) }
type In struct { r: Res, n: int }
fn Eat(-> r: Res) void { discard r }
fn EatU(-> r: U) void { discard r }
fn EatAll(-> r: Res[]) void { discard r }
fn Pass(-> r: Res) Res { return <-r }
fn Peek(r: ref Res) void { Log(r.id) }
fn Reset(r: ref mut Res) void { r.Touch() }
fn End(r: ref mut Res) void { discard r }
extern "C" fn close(fd: int32) int32
type Hold struct { a: Res, u: U, items: Res[], pair: Res[2], o: Option[Res], inner: In, n: int }
`
	const moved, released = "partial moves are not permitted from custom-free types", "automatic field destruction after free would release it again"
	for _, test := range []struct{ name, body, member, want string }{
		{"discard", "discard self.a", "", released},
		{"discard by short name", "discard a", "", released},
		{"discard of an element", "discard self.items[0]", "", released},
		{"discard of a nested field", "discard self.inner.r", "", released},
		{"discard of a nested owner", "discard self.inner", "", released},
		{"consuming call", "Eat(<-self.a)", "", moved},
		{"consuming call by short name", "Eat(<-a)", "", moved},
		{"consuming call on one path", "if self.n > 0 { Eat(<-self.a) }", "", moved},
		{"consuming call that returns it", "discard Pass(<-self.a)", "", moved},
		{"nested field", "Eat(<-self.inner.r)", "", moved},
		{"list", "EatAll(<-self.items)", "", moved},
		{"union", "EatU(<-self.u)", "", moved},
		{"payload", "match self.u {\n        Some(r) => { Eat(<-r) }\n        None => {}\n    }", "", moved},
		{"discarded payload", "match self.o {\n        Some(r) => { discard r }\n        None => {}\n    }", "", moved},
		{"list element", "Eat(<-self.items[0])", "", "cannot be moved out by indexing"},
		{"array element", "Eat(<-self.pair[1])", "", "cannot be moved out of a fixed array"},
		{"through a reference", "let r := ref mut self.a\n    Eat(<-r)", "", "must be Res, got ref mut Res"},
		{"helper that consumes", "self.Help()", "fn Help() void { Eat(<-self.a) }", moved},
		{"helper that discards", "self.Help()", "fn Help() void { discard self.a }", "cannot discard owned field self.a"},
		{"complete self", "discard self", "", "free cannot consume, transfer, or resurrect complete self"},

		{"borrowing calls", "Peek(ref self.a)\n    Reset(ref mut self.a)", "", ""},
		{"callee that ends its borrow", "End(ref mut self.a)", "", ""},
		{"replacement", "self.a = Res { id: 3 }", "", ""},
		{"emptied list", "self.items.Clear()", "", ""},
		{"helper that borrows", "self.Help()", "fn Help() void { self.a.Touch() }", ""},
		{"foreign function named close", "unsafe { Log(int(close(7))) }", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, errors := analyzeSourceWithAnalyzerRaw(t, prelude+"impl Hold {\n    free {\n    "+test.body+"\n    }\n    "+test.member+"\n}\n")
			if test.want == "" {
				if len(errors) != 0 {
					t.Fatalf("errors: %v", errors)
				}
				return
			}
			if len(errors) != 1 || !strings.Contains(errors[0].Message, test.want) {
				t.Fatalf("got %v, want one error with %q", errors, test.want)
			}
		})
	}
}
