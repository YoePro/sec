package sema

import (
	"strings"
	"testing"
)

const spawnBorrowPrefix = `module main

type Box struct { v: int32 }
impl Box {
    fn Get() int32 { return self.v }
}
fn One(b: ref Box) int32 { return b.v }
fn Bump(b: ref mut Box) void { b.v = b.v + 1 }
fn Hold(-> w: Task[int32]) void { discard await w }
fn Own(-> b: Box) int32 { return b.v }

`

// A spawned task or thread keeps its borrowed inputs (ref and ref mut
// arguments, reference arguments, a borrowing receiver, ref captures) as
// active borrows until a definite await or join of its handle. The owner may
// not be written, moved or conflictingly borrowed before that; a handle that
// would leave the function while borrowing is rejected; a failed creation (Err
// arm) releases the borrows.
// Rules: rules/concurrency/spawn.md — §§ 10(8), 12(1)–(3), 13(1)–(3), 13(5);
// rules/memory/borrowing.md — §§ 4, 6.
func TestSpawnBorrowedArgumentsLiveUntilCompletion(t *testing.T) {
	const shared, mutable, escape, unbound = "while it is shared borrowed", "while it is mutably borrowed", "while its spawned execution borrows", "handle leaves this function unawaited"
	for name, tc := range map[string]struct{ body, want string }{
		"write after ref":      {"fn F() void {\n    let mut v := Box { v: 1 }\n    let w := try spawn One(ref v) { Err(_) => { return } }\n    v.v = 2\n    discard await w\n}\n", shared},
		"write after await":    {"fn F() void {\n    let mut v := Box { v: 1 }\n    let w := try spawn One(ref v) { Err(_) => { return } }\n    discard await w\n    v.v = 2\n}\n", ""},
		"read during ref mut":  {"fn F() void {\n    let mut v := Box { v: 1 }\n    let w := try spawn Bump(ref mut v) { Err(_) => { return } }\n    let n := v.v\n    discard n\n    discard await w\n}\n", mutable},
		"move after ref":       {"fn F() void {\n    let v := Box { v: 1 }\n    let w := try spawn One(ref v) { Err(_) => { return } }\n    discard Own(<-v)\n    discard await w\n}\n", "cannot move v while it is borrowed"},
		"reference argument":   {"fn F() void {\n    let mut v := Box { v: 1 }\n    let r := ref v\n    let w := try spawn One(r) { Err(_) => { return } }\n    v.v = 2\n    discard await w\n}\n", shared},
		"borrowing receiver":   {"fn F() void {\n    let mut v := Box { v: 1 }\n    let w := try spawn v.Get() { Err(_) => { return } }\n    v.v = 2\n    discard await w\n}\n", shared},
		"ref capture":          {"fn F() void {\n    let mut v := Box { v: 1 }\n    let w := try spawn capture(ref v) fn() int32 { return v.v } { Err(_) => { return } }\n    v.v = 2\n    discard await w\n}\n", shared},
		"thread then join":     {"fn F() void {\n    let mut v := Box { v: 1 }\n    let w := try spawn thread One(ref v) { Err(_) => { return } }\n    join w\n    v.v = 2\n}\n", ""},
		"thread before join":   {"fn F() void {\n    let mut v := Box { v: 1 }\n    let w := try spawn thread One(ref v) { Err(_) => { return } }\n    v.v = 2\n    join w\n}\n", shared},
		"await on one path":    {"fn F(flag: bool) void {\n    let mut v := Box { v: 1 }\n    let w := try spawn One(ref v) { Err(_) => { return } }\n    if flag {\n        discard await w\n        v.v = 2\n        return\n    }\n    v.v = 3\n    discard await w\n}\n", shared},
		"match then await":     {"fn F() void {\n    let mut v := Box { v: 1 }\n    match spawn One(ref v) {\n        Ok(w) => { discard await w }\n        Err(_) => { v.v = 4 }\n    }\n    v.v = 2\n}\n", ""},
		"handle moved away":    {"fn F() void {\n    let v := Box { v: 1 }\n    let w := try spawn One(ref v) { Err(_) => { return } }\n    Hold(<-w)\n}\n", escape},
		"handle returned":      {"fn F() Task[int32] {\n    let v := Box { v: 1 }\n    let w := try spawn One(ref v) { Err(_) => { panic \"x\" } }\n    return w\n}\n", escape},
		"spawn returned":       {"fn F() Result[Task[int32], TaskSpawnError] {\n    let v := Box { v: 1 }\n    return spawn One(ref v)\n}\n", unbound},
		"spawn passed on":      {"fn F() void {\n    let v := Box { v: 1 }\n    Hold(try spawn One(ref v) { Err(_) => { return } })\n}\n", unbound},
		"owned input returned": {"fn F() Result[Task[int32], TaskSpawnError] {\n    let v := Box { v: 1 }\n    return spawn Own(<-v)\n}\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, errs := analyzeSourceWithAnalyzerRaw(t, spawnBorrowPrefix+tc.body)
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatal(errs)
				}
				return
			}
			for _, err := range errs {
				if strings.Contains(err.Message, tc.want) {
					return
				}
			}
			t.Fatalf("want %q, got %v", tc.want, errs)
		})
	}
}
