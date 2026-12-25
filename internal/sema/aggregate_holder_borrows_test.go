package sema

import "testing"

// Every way a value that carries references can be stored, moved, copied,
// constructed, unwrapped or inserted makes the receiving holder keep the
// borrows, and none lets a reference leave the storage it refers to.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 8.1(7), 8.2, 12-14, 15.3
//   - rules/memory/references.md — §§ 7, 10
//   - rules/memory/lifetime_analysis.md — §§ 11, 14, 28
//   - rules/declarations/impl.md — §§ 15-16, 18
func TestAggregateHoldersKeepTheirBorrows(t *testing.T) {
	checkConformance(t, "type Box struct { S: ref int[] }\n", []conformanceCase{
		{"method local", "impl Box { fn Set() void { let a: int[1] := [1]\n S = ref a[..] } }", "cannot store reference to local variable a"},
		{"method local self", "impl Box { fn Set() void { let a: int[1] := [1]\n self.S = ref a[..] } }", "cannot store reference to local variable a"},
		{"method param self", "impl Box { fn Set(s: ref int[]) void { self.S = s } }", "no proven outlives relationship"},
		{"init param", "impl Box { init(s: ref int[]) { S = s } }", ""},
		{"init param self", "impl Box { init(s: ref int[]) { self.S = s } }", ""},
		{"init local", "impl Box { init() { let a: int[1] := [1]\n S = ref a[..] } }", "cannot store reference to local variable a"},
		{"init local self", "impl Box { init() { let a: int[1] := [1]\n self.S = ref a[..] } }", "cannot store reference to local variable a"},
		{"init owned param", "impl Box { init(a: int[1]) { S = ref a[..] } }", "cannot store reference to local variable a"},
		{"init result", "impl Box { init(s: ref int[]) { S = s } }\nfn F() void {\n let mut b: int[1] := [1]\n let x := new Box(ref b[..])\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"init escape", "impl Box { init(s: ref int[]) { S = s } }\nfn F() Box {\n let mut b: int[1] := [1]\n return new Box(ref b[..])\n}", "cannot return value containing reference to local variable b"},
		{"static local", "let mut G: Option[ref int] := None\nfn F() void {\n let a := 1\n G = Some(ref a)\n}", "into static storage G"},
		{"static param", "let mut G: Option[ref int] := None\nfn F(a: ref int) void {\n G = Some(a)\n}", "into static storage G"},
		{"static same", "let mut G: Option[ref int] := None\nlet mut N: int := 3\nfn F() void {\n G = Some(ref N)\n G = None\n}", ""},
		{"init aggregate param", "type V struct { S: ref int[] }\ntype W struct { In: V }\nimpl W { init(v: V) { In = v } }\nfn F() void {\n let mut b: int[1] := [1]\n let x := new W(V { S: ref b[..] })\n b[0] = 7\n discard x.In.S.Len\n}", "borrowed"},
		{"init aggregate param field", "type V struct { S: ref int[] }\nimpl Box { init(v: V) { S = v.S } }\nfn F() void {\n let mut b: int[1] := [1]\n let x := new Box(V { S: ref b[..] })\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"init unrelated param", "impl Box { init(s: ref int[], n: ref int) { S = s\n discard n } }\nfn F() void {\n let b: int[1] := [1]\n let mut n := 1\n let x := new Box(ref b[..], ref n)\n n = 7\n discard x.S.Len\n}", ""},
		{"init last use", "impl Box { init(s: ref int[]) { S = s } }\nfn F() void {\n let mut b: int[1] := [1]\n let x := new Box(ref b[..])\n discard x.S.Len\n b[0] = 7\n}", ""},
		{"init option", "type O struct { S: Option[ref int] }\nimpl O { init(s: ref int) { S = Some(s) } }\nfn F() void {\n let mut b := 1\n let x := new O(ref b)\n b = 7\n discard x\n}", "borrowed"},
		{"init branches", "type T struct { S: ref int }\nimpl T { init(a: ref int, b: ref int, c: bool) { if c {\n S = a\n } else {\n S = b\n } } }\nfn F() void {\n let a := 1\n let mut b := 1\n let x := new T(ref a, ref b, true)\n b = 7\n discard x\n}", "borrowed"},
		{"init fallible", "impl Box { init(s: ref int[]) E {\n if s.Len == 0u {\n return Err(E.Failed)\n }\n S = s } }\ntype E enum error {\n Failed\n}\nfn F() Result[void, E] {\n let mut b: int[1] := [1]\n let x := try new Box(ref b[..])\n b[0] = 7\n discard x.S.Len\n return Ok()\n}", "borrowed"},
		{"try aggregate", "type E enum error {\n Failed\n}\nfn Make(s: ref int[]) Result[Box, E] { return Ok(Box { S: s }) }\nfn F() Result[void, E] {\n let mut b: int[1] := [1]\n let x := try Make(ref b[..])\n b[0] = 7\n discard x.S.Len\n return Ok()\n}", "borrowed"},
		{"try aggregate escape", "type E enum error {\n Failed\n}\nfn Make(s: ref int[]) Result[Box, E] { return Ok(Box { S: s }) }\nfn F() Result[Box, E] {\n let mut b: int[1] := [1]\n let x := try Make(ref b[..])\n return Ok(x)\n}", "reference to local variable b"},
		{"try option aggregate", "fn Make(s: ref int[]) Option[Box] { return Some(Box { S: s }) }\nfn F() void {\n let mut b: int[1] := [1]\n let x := try Make(ref b[..]) {\n None => return\n }\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"match aggregate", "fn Make(s: ref int[]) Option[Box] { return Some(Box { S: s }) }\nfn F() void {\n let mut b: int[1] := [1]\n match Make(ref b[..]) {\n Some(x) => {\n b[0] = 7\n discard x.S.Len\n }\n None => { }\n }\n}", "borrowed"},
		{"match local aggregate", "fn Make(s: ref int[]) Option[Box] { return Some(Box { S: s }) }\nfn F() void {\n let mut b: int[1] := [1]\n let o := Make(ref b[..])\n match o {\n Some(x) => {\n b[0] = 7\n discard x.S.Len\n }\n None => { }\n }\n}", "borrowed"},
		{"opaque call", "fn Keep(f: fn(ref int[]) Box) void {\n let mut b: int[1] := [1]\n let x := f(ref b[..])\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"list append", "fn F() void {\n let mut b: int[1] := [1]\n let mut l: Box[] := []\n discard l.Append(Box { S: ref b[..] })\n b[0] = 7\n discard l[0].S.Len\n}", "borrowed"},
		{"list param", "fn F(l: ref mut list[Box], s: ref int[]) void {\n discard l.Append(Box { S: s })\n}", "no proven outlives relationship"},
		{"list param local", "fn F(l: ref mut list[Box]) void {\n let b: int[1] := [1]\n discard l.Append(Box { S: ref b[..] })\n}", "cannot store reference to local variable b"},
		{"list member", "type H struct { L: Box[] }\nimpl H { fn F(s: ref int[]) void {\n discard L.Append(Box { S: s })\n} }", "no proven outlives relationship"},
		{"list escape", "fn F() Box[] {\n let b: int[1] := [1]\n let mut l: Box[] := []\n discard l.Append(Box { S: ref b[..] })\n return l\n}", "cannot return value containing reference to local variable b"},
		{"list returned", "fn F(s: ref int[]) Box[] {\n let mut l: Box[] := []\n discard l.Append(Box { S: s })\n return l\n}", ""},
		{"list returned borrowed", "fn L(s: ref int[]) Box[] {\n let mut l: Box[] := []\n discard l.Append(Box { S: s })\n return l\n}\nfn F() void {\n let mut b: int[1] := [1]\n let l := L(ref b[..])\n b[0] = 7\n discard l[0].S.Len\n}", "borrowed"},
		{"list of refs", "fn F() void {\n let mut b := 1\n let mut l: (ref int)[] := []\n discard l.Append(ref b)\n b = 7\n discard l[0]\n}", "borrowed"},
		{"for element", "fn F() void {\n let mut b: int[1] := [1]\n let l: Box[1] := [Box { S: ref b[..] }]\n for x in l {\n b[0] = 7\n discard x.S.Len\n }\n}", "borrowed"},
		{"for list", "fn L(s: ref int[]) Box[] {\n let mut l: Box[] := []\n discard l.Append(Box { S: s })\n return l\n}\nfn F() void {\n let mut b: int[1] := [1]\n for x in L(ref b[..]) {\n b[0] = 7\n discard x.S.Len\n }\n}", "borrowed"},
		{"match direct", "fn Make(s: ref int) Option[ref int] { return Some(s) }\nfn F() void {\n let mut b := 1\n match Make(ref b) {\n Some(x) => {\n b = 7\n discard x\n }\n None => { }\n }\n}", "borrowed"},
		{"if some", "fn Make(s: ref int[]) Option[Box] { return Some(Box { S: s }) }\nfn F() void {\n let mut b: int[1] := [1]\n if Make(ref b[..]) is Some(x) {\n b[0] = 7\n discard x.S.Len\n }\n}", "borrowed"},
		{"match union", "type U union { A { S: ref int[], N: int }, C }\nfn F() void {\n let mut b: int[1] := [1]\n let u := U.A { S: ref b[..], N: 1 }\n match u {\n A { S: s, N: n } => {\n b[0] = 7\n discard n\n discard s.Len\n }\n C => { }\n }\n}", "borrowed"},
		{"match mutable payload", "type M struct { P: ref mut int[] }\nfn F() void {\n let mut b: int[1] := [1]\n let o: Option[M] := Some(M { P: ref mut b[..] })\n match o {\n Some(x) => {\n let mut y :<- x\n y.P[0] = 3\n }\n None => { }\n }\n b[0] = 7\n}", ""},
		{"match mutable payload used", "type M struct { P: ref mut int[] }\nfn F() void {\n let mut b: int[1] := [1]\n let o: Option[M] := Some(M { P: ref mut b[..] })\n match o {\n Some(x) => {\n let mut y :<- x\n b[0] = 7\n y.P[0] = 3\n }\n None => { }\n }\n}", "borrowed"},
		{"match value aggregate", "type C enum { P, Q }\nfn F(c: C) void {\n let mut b: int[1] := [1]\n let x := match c {\n P => Box { S: ref b[..] }\n Q => Box { S: ref b[..] }\n }\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"block value aggregate", "fn F() void {\n let mut b: int[1] := [1]\n let x := {\n return Box { S: ref b[..] }\n }\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"copy index", "fn F() void {\n let mut b: int[1] := [1]\n let l: Box[1] := [Box { S: ref b[..] }]\n let x := l[0]\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"copy index list", "fn F() void {\n let mut b: int[1] := [1]\n let mut l: Box[] := []\n discard l.Append(Box { S: ref b[..] })\n let x := l[0]\n discard l.Clear()\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"copy nested", "type N struct { B: Box }\nfn F() void {\n let mut b: int[1] := [1]\n let n := N { B: Box { S: ref b[..] } }\n let x := n.B\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"two appends", "fn F() void {\n let mut b: int[1] := [1]\n let c: int[1] := [1]\n let mut l: Box[] := []\n discard l.Append(Box { S: ref b[..] })\n discard l.Append(Box { S: ref c[..] })\n b[0] = 7\n discard l[0].S.Len\n}", "borrowed"},
		{"two unknown stores", "fn F() void {\n let mut b: int[1] := [1]\n let c: int[1] := [1]\n let mut l: Box[2] := [Box { S: ref c[..] }, Box { S: ref c[..] }]\n for i in 0..<2 {\n l[i] = Box { S: ref b[..] }\n l[i] = Box { S: ref c[..] }\n }\n b[0] = 7\n discard l[0].S.Len\n}", "borrowed"},
		{"match direct value", "type C enum { P, Q }\nfn F(c: C) void {\n let mut b := 1\n let x := match c {\n P => ref b\n Q => ref b\n }\n b = 7\n discard x\n}", "borrowed"},
		{"copy index direct", "fn F() void {\n let mut b := 1\n let l: (ref int)[1] := [ref b]\n let x := l[0]\n b = 7\n discard x\n}", "borrowed"},
		{"copy index list direct", "fn F() void {\n let mut b := 1\n let mut l: (ref int)[] := []\n discard l.Append(ref b)\n let x := l[0]\n b = 7\n discard x\n}", "borrowed"},
		{"map", "fn F() Result[void, CollectionError] {\n let mut b: int[1] := [1]\n let mut m: map[int, Box] := map[int, Box] {}\n let x := Box { S: ref b[..] }\n try m[1] = x\n b[0] = 7\n discard m.Len\n return Ok()\n}", "borrowed"},
		{"move mutable", "type M struct { P: ref mut int[] }\nfn F() void {\n let mut b: int[1] := [1]\n let x := M { P: ref mut b[..] }\n let mut y :<- x\n b[0] = 7\n y.P[0] = 3\n}", "borrowed"},
		{"match mutable payload direct", "type M struct { P: ref mut int[] }\nfn F() void {\n let mut b: int[1] := [1]\n let o: Option[M] := Some(M { P: ref mut b[..] })\n match o {\n Some(x) => {\n b[0] = 7\n discard x\n }\n None => { }\n }\n}", "borrowed"},
		{"option with an empty return", "fn Make(s: ref int[], c: bool) Option[Box] {\n if c {\n return Some(Box { S: s })\n }\n return None\n}\nfn F() void {\n let mut b: int[1] := [1]\n let x := Make(ref b[..], true)\n b[0] = 7\n discard x\n}", "borrowed"},
		{"recursive result", "fn Make(s: ref int[], n: int) Box {\n return Make(s, n - 1)\n}\nfn F() void {\n let mut b: int[1] := [1]\n let x := Make(ref b[..], 1)\n b[0] = 7\n discard x.S.Len\n}", "borrowed"},
		{"init with a field set on one path", "type O struct { S: Option[Box] }\nimpl O { init(s: ref int[], c: bool) {\n S = None\n if c {\n S = Some(Box { S: s })\n } } }\nfn F() void {\n let mut b: int[1] := [1]\n let x := new O(ref b[..], true)\n b[0] = 7\n discard x\n}", "borrowed"},
		{"construction finished", "type O struct { S: Option[Box] }\nimpl O { init(s: ref int[], c: bool) {\n S = None\n if c {\n S = Some(Box { S: s })\n } } }\nfn F() void {\n let mut b: int[1] := [1]\n let y := Box { S: ref b[..] }\n discard y\n let x := new O(ref b[..], true)\n discard x\n b[0] = 7\n}", ""},
		{"unknown stored on one path", "type O struct { S: Option[Box] }\nfn F(f: fn(ref int[]) Option[Box], c: bool) void {\n let mut b: int[1] := [1]\n let mut x := O { S: None }\n if c {\n x.S = f(ref b[..])\n }\n b[0] = 7\n discard x\n}", "borrowed"},
		{"swap own", "type Two struct { A: ref int, B: ref int }\nimpl Two { fn Set() void { A = B } }", ""},
		{"swap own self", "type Two struct { A: ref int, B: ref int }\nimpl Two { fn Set() void { self.A = self.B } }", ""},
	})
}
