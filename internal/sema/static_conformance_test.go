package sema

import "testing"

// staticPrelude declares one owner of every nominal kind that may have static
// members (static.md § 13).
const staticPrelude = `type Counter struct { value: int }
type Color enum { Red, Blue }
type Fig union { None_, Line(int) }
type Id int
type Box[T] struct { item: T }
impl Counter {
    static let Maximum := 100
    static let mut Total := 0
    static fn Zero() Counter { return Counter { value: 0 } }
    static property Count: int { get { return Counter.Total } set n { Counter.Total = n } }
    fn Value() int { return self.value }
}
impl Color { static let First := Color.Red
    static fn Pick() Color { return Color.First } }
impl Fig { static let mut Made := 0
    static fn Unit() Fig { Fig.Made += 1
        return Fig.Line(1) } }
impl Id { static let Invalid := Id(-1)
    static fn Of(n: int) Id { return Id(n) } }
impl Box[T] { static let mut Made := 0
    static fn Of(item: T) Box[T] { Box[T].Made += 1
        return Box[T] { item: item } } }
let Fixed := 1
let mut Shared := 1
`

// TestStaticConformance follows the static rulebook: each case is one rule.
// An empty want means the source is valid.
// Rules: rules/declarations/static.md — §§ 1-16, 23-24, 28.
func TestStaticConformance(t *testing.T) {
	checkConformance(t, staticPrelude, []conformanceCase{
		{"§2 write to an immutable static", fnBody("", "Counter.Maximum = 1"), "immutable"},
		{"§2 write to a mutable static", fnBody("", "Counter.Total = 1\nCounter.Total += 2"), ""},
		{"§3 write to an immutable module value", fnBody("", "Fixed = 2"), "immutable"},
		{"§3 a module value needs a value", "let Missing: int", "Missing"},
		{"§4 a local static keeps its scope", "fn F() void { static let mut n := 0\nn += 1 }\nfn G() int { return n }", "undefined variable n"},
		{"§4 a local static cannot capture a parameter", "fn F(p: int) int { static let n := p\nreturn n }", "compile-time"},
		{"§4 a local static cannot capture a local", "fn F() int { let p := 1\nstatic let n := p\nreturn n }", "compile-time"},
		{"§5 a returned reference", "fn F() ref int { static let n := 1\nreturn ref n }", ""},
		{"§5 a static reference", "let R := ref Shared", ""},
		{"§5 mutable reference to an immutable static", "let R := ref mut Fixed", "immutable"},
		{"§5 reference to a computed value", "let R := ref (Fixed + 1)", "ref"},
		{"§5 two returned mutable references overlap", "fn Get() ref mut int { return ref mut Shared }\nfn F() int { let a := Get()\nlet b := Get()\n*a = 1\n*b = 2\nreturn *a }", "mutably borrowed"},
		{"§5 a write under a returned mutable reference", "fn Get() ref mut int { return ref mut Shared }\nfn F() int { let a := Get()\nShared = 2\nreturn *a }", "mutably borrowed"},
		{"§5A move out of a static", "type Res struct { id: int }\nimpl Res { free { } }\nlet mut Held := Res { id: 1 }\n" + fnBody("", "let taken :<- Held\ndiscard taken"), "static storage"},
		{"§5A discard of a static", "type Res struct { id: int }\nimpl Res { free { } }\nlet mut Held := Res { id: 1 }\n" + fnBody("", "discard Held"), "static storage"},
		{"§5A replacement", "type Res struct { id: int }\nimpl Res { free { } }\nlet mut Held := Res { id: 1 }\n" + fnBody("", "Held = Res { id: 2 }"), ""},
		{"§6 an instance member", "type P struct { X: int }\nimpl P { let K := 1 }", "not implemented"},
		{"§6 a static and a field", "type P struct { X: int }\nimpl P { static let X := 1 }", "X"},
		{"§6 a static and a method", "type P struct { X: int }\nimpl P { static let K := 1\nfn K() int { return 1 } }", "K"},
		{"§6 a static in a second fragment", "impl extends Counter { static let Total := 1 }", "Total"},
		{"§8 an array length", "fn F(p: byte[Counter.Maximum]) byte[Counter.Maximum + 0] { return p }", ""},
		{"§8 an array length from mutable storage", "fn F(p: byte[Counter.Total + 1]) void { }", "length"},
		{"§8 static storage through a value", fnBody("c: Counter", "discard c.Total"), "must be accessed through type Counter"},
		{"§8 static method through a value", fnBody("c: Counter", "discard c.Zero()"), "through type Counter"},
		{"§8 static property through a value", fnBody("c: Counter", "discard c.Count"), "Count"},
		{"§8 instance method through the type", fnBody("", "discard Counter.Value()"), "Counter.Value requires an instance receiver"},
		{"§8 instance field through the type", fnBody("", "discard Counter.value"), "instance field Counter.value requires a value receiver"},
		{"§9 self in a static method", "type P struct { X: int }\nimpl P { static fn F() int { return self.X } }", "self cannot be used in static method F"},
		{"§9 a field in a static method", "type P struct { X: int }\nimpl P { static fn F() int { return X } }", "X"},
		{"§9 static function outside impl", "static fn F() void { }", "static"},
		{"§11 self in a static property", "type P struct { X: int }\nimpl P { static property N: int { get { return self.X } } }", "self cannot be used in static property N"},
		{"§12 setter through the type", fnBody("", "Counter.Count = 3\nCounter.Count += 1"), ""},
		{"§12 a setter without a parameter", "type P struct { X: int }\nimpl P { static let mut T := 0\nstatic property N: int { get { return P.T } set { P.T = value } } }", "set"},
		{"§13 enum", fnBody("", "discard Color.Pick() == Color.First"), ""},
		{"§13 union", fnBody("", "discard Fig.Unit()\nlet m := Fig.Made\ndiscard m"), ""},
		{"§13 named scalar", fnBody("", "discard Id.Of(2) == Id.Invalid"), ""},
		{"§14 generic members", fnBody("", "discard Box[int].Of(1)\ndiscard Box[int].Made + Box[bool].Made"), ""},
		{"§14 a generic member without arguments", fnBody("", "discard Box.Made"), "Box"},
		{"§15 a function", "fn F() int { return 2 }\nlet N := F() + 1", ""},
		{"§15 a foreign function", "unsafe extern \"C\" fn Probe() int\nlet N := unsafe Probe()", "compile-time"},
		{"§15 a mutable static", "let N := Shared + 1", ""},
		{"§16 a cycle", "let A := B\nlet B := C\nlet C := A", "cyclic static initialization: A -> B -> C -> A"},
		{"§16 a typed cycle", "let A: int := B\nlet B: int := A", "cyclic static initialization: A -> B -> A"},
		{"§16 later declarations", "let A := B + 1\nlet B := F()\nfn F() int { return 1 }", ""},
		{"§24 a private member", "type P struct { X: int }\nimpl P { static let __K := 1\nstatic fn F() int { return P.__K } }", ""},
	})
}
