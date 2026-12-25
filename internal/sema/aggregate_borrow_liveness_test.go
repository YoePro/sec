package sema

import "testing"

// The borrow an aggregate holds ends after the last required use of the
// aggregate, not at the end of its scope. Copies, derived references, loops,
// defers, closures and cleanup keep it.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 8.1(4)-(14), 8.2
//   - rules/memory/lifetime_analysis.md — § 14
func TestAggregateBorrowEndsAfterItsLastUse(t *testing.T) {
	prelude := `
type M struct { P: ref mut int[], N: int }
type V struct { S: ref int[] }
type Nest struct { In: V }
type Owned struct { S: ref int[], Items: int[] }
type Freed struct { S: ref int[] }
impl Freed { free { discard self.S.Len } }
fn Flag() bool { return true }
fn Put(s: ref mut int[]) void { s[0] += 1 }
fn Look(s: ref int[]) void { discard s.Len }
fn Of(v: V) ref int[] { return v.S }
fn Wrap(s: ref int[]) V { return V { S: s } }
fn Maybe(s: ref int[]) Option[V] { return Some(V { S: s }) }
fn Kept(v: V) Nest { return Nest { In: v } }
`
	body := func(text string) string {
		return "fn F() void {\n let mut a: int[3] := [1, 2, 3]\n let mut b: int[3] := [1, 2, 3]\n b[0] = 2\n" + text + "\n}"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"mutable field", body(" let mut m := M { P: ref mut a[0..1], N: 0 }\n m.P[0] = 3\n a[0] = 7"), ""},
		{"mutable field used later", body(" let mut m := M { P: ref mut a[0..1], N: 0 }\n a[0] = 7\n m.P[0] = 3"), "mutably borrowed"},
		{"never used again", body(" let v := V { S: ref a[..] }\n discard v\n a[0] = 7"), ""},
		{"nested", body(" let n := Nest { In: V { S: ref a[..] } }\n Look(n.In.S)\n a[0] = 7"), ""},
		{"nested used later", body(" let n := Nest { In: V { S: ref a[..] } }\n a[0] = 7\n Look(n.In.S)"), "shared borrowed"},
		{"copy keeps it", body(" let v := V { S: ref a[..] }\n let w := v\n Look(v.S)\n a[0] = 7\n Look(w.S)"), "shared borrowed"},
		{"field copy keeps it", body(" let v := V { S: ref a[..] }\n let s := v.S\n Look(v.S)\n a[0] = 7\n Look(s)"), "shared borrowed"},
		{"copy into another aggregate", body(" let v := V { S: ref a[..] }\n let n := Nest { In: v }\n Look(v.S)\n a[0] = 7\n Look(n.In.S)"), "shared borrowed"},
		{"through a call result", body(" let v := V { S: ref a[..] }\n let n := Kept(v)\n Look(v.S)\n a[0] = 7\n Look(n.In.S)"), "shared borrowed"},
		{"reference returned from the aggregate", body(" let v := V { S: ref a[..] }\n let s := Of(v)\n a[0] = 7\n Look(s)"), "shared borrowed"},
		{"stored into an outer aggregate", body(" let mut outer := V { S: ref b[..] }\n let v := V { S: ref a[..] }\n outer.S = v.S\n a[0] = 7\n Look(outer.S)"), "shared borrowed"},
		{"outer aggregate finished", body(" let mut outer := V { S: ref b[..] }\n let v := V { S: ref a[..] }\n outer.S = v.S\n Look(outer.S)\n a[0] = 7"), ""},
		{"replaced field", body(" let mut v := V { S: ref a[..] }\n v.S = ref b[..]\n b[0] = 7\n Look(v.S)"), "shared borrowed"},
		{"replaced field releases the old one", body(" let mut v := V { S: ref a[..] }\n v.S = ref b[..]\n a[0] = 7\n Look(v.S)"), ""},
		{"replaced on one path", body(" let mut v := V { S: ref a[..] }\n if Flag() {\n v.S = ref b[..]\n }\n a[0] = 7\n Look(v.S)"), "shared borrowed"},
		{"stored on one path", body(" let mut v := V { S: ref a[..] }\n if Flag() {\n v.S = ref b[..]\n }\n b[0] = 7\n Look(v.S)"), "shared borrowed"},
		{"stored in an element", body(" let mut v: V[2] := [V { S: ref a[..] }, V { S: ref a[..] }]\n v[1] = V { S: ref b[..] }\n b[0] = 7\n Look(v[1].S)"), "shared borrowed"},
		{"stored below an element", body(" let mut v: V[2] := [V { S: ref a[..] }, V { S: ref a[..] }]\n v[1].S = ref b[..]\n b[0] = 7\n Look(v[1].S)"), "shared borrowed"},
		{"stored at an unknown element", body(" let mut v: V[2] := [V { S: ref a[..] }, V { S: ref a[..] }]\n for i in 0..<2 {\n v[i] = V { S: ref b[..] }\n }\n a[0] = 7\n Look(v[1].S)"), "shared borrowed"},
		{"stored by a call", body(" let mut v := V { S: ref a[..] }\n v = Wrap(ref b[..])\n b[0] = 7\n Look(v.S)"), "shared borrowed"},
		{"field stored by a call", body(" let mut n := Nest { In: V { S: ref a[..] } }\n n.In = Wrap(ref b[..])\n b[0] = 7\n Look(n.In.S)"), "shared borrowed"},
		{"stored in a loop", body(" let mut v := V { S: ref a[..] }\n for _ in 0..<2 {\n Look(v.S)\n b[0] = 7\n v.S = ref b[..]\n }"), "previous loop iteration"},
		{"stored by a method", "type Box struct { S: ref int[] }\nimpl Box { fn Set(s: ref int[]) void { S = s } }\nfn F() void {\n let a: int[1] := [1]\n let mut b: int[1] := [1]\n let mut x := Box { S: ref a[..] }\n x.Set(ref b[..])\n b[0] = 7\n Look(x.S)\n}", "no proven outlives relationship"},
		{"stored through a parameter", "fn Set(v: ref mut V, s: ref int[]) void { v.S = s }\nfn F() void {\n let a: int[1] := [1]\n let mut b: int[1] := [1]\n let mut x := V { S: ref a[..] }\n Set(ref mut x, ref b[..])\n b[0] = 7\n Look(x.S)\n}", "no proven outlives relationship"},
		{"stored mutable", body(" let mut m := M { P: ref mut a[..], N: 0 }\n m.P = ref mut b[..]\n b[0] = 7\n m.P[0] = 1"), "mutably borrowed"},
		{"made by a call", body(" let v := Wrap(ref a[..])\n Look(v.S)\n a[0] = 7"), ""},
		{"made by a call used later", body(" let v := Wrap(ref a[..])\n a[0] = 7\n Look(v.S)"), "shared borrowed"},
		{"option", body(" let v := Maybe(ref a[..])\n if v is Some { discard Flag() }\n a[0] = 7"), ""},
		{"array of aggregates", body(" let v: V[2] := [V { S: ref a[..] }, V { S: ref b[..] }]\n Look(v[0].S)\n a[0] = 7"), ""},
		{"array element used later", body(" let v: V[2] := [V { S: ref a[..] }, V { S: ref b[..] }]\n a[0] = 7\n Look(v[1].S)"), "shared borrowed"},
		{"loop backedge", body(" let v := V { S: ref a[..] }\n for _ in 0..<2 {\n Look(v.S)\n a[0] = 7\n }"), "shared borrowed"},
		{"two possible owners finished", body(" let mut v := V { S: ref a[..] }\n if Flag() {\n v.S = ref b[..]\n }\n Look(v.S)\n a[0] = 7\n b[0] = 7"), ""},
		{"two possible owners", body(" let mut v := V { S: ref a[..] }\n if Flag() {\n v.S = ref b[..]\n }\n let w := v\n Look(v.S)\n b[0] = 7\n Look(w.S)"), "shared borrowed"},
		{"inside one iteration", body(" for _ in 0..<2 {\n let v := V { S: ref a[..] }\n Look(v.S)\n a[0] = 7\n }"), ""},
		{"one branch", body(" let v := V { S: ref a[..] }\n if Flag() {\n Look(v.S)\n } else {\n a[0] = 7\n }"), ""},
		{"after a branch", body(" let v := V { S: ref a[..] }\n if Flag() {\n a[0] = 7\n }\n Look(v.S)"), "shared borrowed"},
		{"defer", body(" let v := V { S: ref a[..] }\n defer { Look(v.S) }\n a[0] = 7"), "borrowed"},
		{"closure", body(" let v := V { S: ref a[..] }\n let f := capture(ref v) fn() void { Look(v.S) }\n a[0] = 7\n f()"), "borrowed"},
		{"owner with cleanup", body(" let v := Freed { S: ref a[..] }\n Look(v.S)\n a[0] = 7"), "shared borrowed"},
		{"view", "fn F() void {\n let mut s := \"abc\"\n let v := s[..1]\n discard v\n s = \"x\"\n}", ""},
	})
}
