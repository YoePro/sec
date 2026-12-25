package sema

import (
	"fmt"
	"sec/internal/lexer"
	"sec/internal/parser"
	"strings"
	"testing"
)

type conformanceCase struct{ name, source, want string }

// checkConformance analyzes one source per rulebook requirement; an empty want
// means the source is valid.
func checkConformance(t *testing.T, prelude string, cases []conformanceCase) {
	t.Helper()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			p := parser.New(lexer.New("module main\n" + prelude + test.source))
			result := p.Parse()
			var messages []string
			for _, err := range p.Errors() {
				messages = append(messages, fmt.Sprint(err))
			}
			if !result.HasErrors {
				for _, err := range NewAnalyzer().Analyze(result.Program) {
					messages = append(messages, err.Message+" "+err.Help)
				}
			}
			if test.want == "" {
				if len(messages) != 0 {
					t.Fatalf("unexpected errors: %v", messages)
				}
				return
			}
			for _, err := range messages {
				if strings.Contains(err, test.want) {
					return
				}
			}
			t.Fatalf("want an error with %q, got %v", test.want, messages)
		})
	}
}

// One case for every diagnostic the enum rulebook requires, and for the valid
// side of the same rule.
// Rules: rules/declarations/enums.md — §§ 4–18.
func TestEnumRulebookConformance(t *testing.T) {
	checkConformance(t, `
enum Color {
    Red,
    Green,
    Blue = 7,
}
enum Port bit[2] {
    Off,
    On,
}
enum Word string {
    Yes = "yes",
    No  = "no",
}
fn Runtime() int {
    return 3
}
`, []conformanceCase{
		{"duplicate member", "enum A { X, X }\n", "duplicate"},
		{"invalid underlying type", "enum A bool { X }\n", "underlying"},
		{"empty", "enum A {}\n", "must declare at least one value"},
		{"initializer not constant", "enum A { X = Runtime() }\n", "constant"},
		{"initializer not representable", "enum A byte { X = 256 }\n", "256"},
		{"string member without initializer", "enum A string { X }\n", "initializer"},
		{"string initializer not constant", "enum A string { X = Runtime().ToString() }\n", "string"},
		{"iota in a string enum", "enum A string { X = iota }\n", "iota"},
		{"iota outside an enum", "fn F() int {\n    return iota\n}\n", "iota"},
		{"two defaults", "enum A { X default, Y default }\n", "default"},
		{"undeclared constant", "fn F() void {\n    let c := Color(5)\n    discard c\n}\n", "5"},
		{"declared constant", "fn F() void {\n    let c := Color(7)\n    discard c\n}\n", ""},
		{"bit value too wide", "fn F() void {\n    let p := Port(4)\n    discard p\n}\n", "4"},
		{"undeclared bit value", "fn F() void {\n    let p := Port(3)\n    discard p\n}\n", ""},
		{"runtime conversion without try", "fn F(n: int) void {\n    let c: Color := Color(n)\n    discard c\n}\n", "try"},
		{"runtime conversion with try", "fn F(n: int) Result[Color, EnumValueError] {\n    return Ok(try Color(n))\n}\n", ""},
		{"undeclared string", "fn F() void {\n    let w := Word(\"maybe\")\n    discard w\n}\n", "maybe"},
		{"runtime string without try", "fn F(s: string) void {\n    let w: Word := Word(s)\n    discard w\n}\n", "try"},
		{"non-exhaustive closed match", "fn F(c: Color) int {\n    return match c {\n        Red => 1\n        Green => 2\n    }\n}\n", "non-exhaustive match for closed enum"},
		{"exhaustive closed match", "fn F(c: Color) int {\n    return match c {\n        Red => 1\n        Green => 2\n        Blue => 3\n    }\n}\n", ""},
		{"non-exhaustive open match", "fn F(p: Port) int {\n    return match p {\n        Off => 1\n        On => 2\n    }\n}\n", "exhaustive"},
		{"open match with a fallback", "fn F(p: Port) int {\n    return match p {\n        Off => 1\n        On => 2\n        _ => 3\n    }\n}\n", ""},
		{"unknown member in match", "fn F(c: Color) int {\n    return match c {\n        Red => 1\n        Color.Pink => 2\n    }\n}\n", "Pink"},
		{"aliases are one class", "enum A { X = 1, Y = 1 }\nfn F(a: A) int {\n    return match a {\n        X => 1\n    }\n}\n", ""},
		{"implicit from integer", "fn F() Color {\n    return 1\n}\n", "Color"},
		{"implicit to integer", "fn F() int {\n    return Color.Red\n}\n", "int"},
		{"arithmetic", "fn F() int {\n    return Color.Red + 1\n}\n", "+"},
		{"between enums", "fn F(p: Port) Color {\n    return p\n}\n", "Port"},
		{"unknown member", "fn F() Color {\n    return Color.Pink\n}\n", "Pink"},
		{"omitted initializers repeat", "enum A { X = 1 << iota, Y, Z }\nfn F() A {\n    return A(4)\n}\n", ""},
		{"default member", "enum A { X, Y default }\nfn F() A {\n    let mut a: A\n    return a\n}\n", ""},
		{"nested", "type V struct {\n    n: int,\n}\nimpl V {\n    enum Fuel { Petrol, Diesel }\n    fn Best() Fuel {\n        return Fuel.Diesel\n    }\n}\nfn F() V.Fuel {\n    return V.Fuel.Petrol\n}\n", ""},
	})
}

// One case for every required union diagnostic and frontend test.
// Rules: rules/declarations/unions.md — §§ 22–24, 26, 27.
func TestUnionRulebookConformance(t *testing.T) {
	checkConformance(t, `
type Handle struct {
    id: int,
}
impl Handle {
    free {
    }
}
type Form union {
    Dot,
    Line(int),
    Rect { w: int, h: int },
}
type Need union {
    Held { r: ref int, n: int },
    Gone,
}
type Boxed union {
    Full(Handle),
    Pair { a: Handle, b: int },
    Nothing,
}
`, []conformanceCase{
		{"mixed construction", "fn F() void {\n    let a := Form.Dot\n    let b := Form.Line(3)\n    let c := Form.Rect{ w: 1, h: 2 }\n    discard a\n    discard b\n    discard c\n}\n", ""},
		{"omitted defaultable field", "fn F() Form {\n    return Form.Rect{ w: 1 }\n}\n", ""},
		{"omitted nondefaultable field", "fn F() void {\n    let n := Need.Held{ n: 1 }\n    discard n\n}\n", "field r"},
		{"empty union", "type A union {}\n", "union"},
		{"duplicate variant", "type A union { X, X }\n", "duplicate"},
		{"unknown payload", "type A union { X(Missing) }\n", "Missing"},
		{"duplicate payload field", "type A union { X { a: int, a: int } }\n", "duplicate"},
		{"direct recursion", "type A union { X(A), Y }\n", "recursive"},
		{"recursion through an owner", "type A union { X(Owner[A]), Y }\n", ""},
		{"payload missing", "fn F() Form {\n    return Form.Line()\n}\n", "Line"},
		{"payload too many", "fn F() Form {\n    return Form.Line(1, 2)\n}\n", "Line"},
		{"payload type", "fn F() Form {\n    return Form.Line(true)\n}\n", "bool"},
		{"unknown construction field", "fn F() Form {\n    return Form.Rect{ w: 1, d: 2 }\n}\n", "field d"},
		{"duplicate construction field", "fn F() Form {\n    return Form.Rect{ w: 1, w: 2 }\n}\n", "duplicate"},
		{"two defaults", "type A union { X default, Y default }\n", "default"},
		{"default variants", "type A union { X, Y(int) default }\ntype B union { X default, Y }\ntype C union { X, Y { n: int } default }\nfn F() void {\n    let mut a: A\n    let mut b: B\n    let mut c: C\n    discard a\n    discard b\n    discard c\n}\n", ""},
		{"default without a default payload", "type A union { X(ref int) default, Y }\n", "default"},
		{"empty binding read", "fn F() Form {\n    let mut s: Form\n    return s\n}\n", "empty"},
		{"empty binding borrowed", "fn G(s: ref Form) void {\n    discard s\n}\nfn F() void {\n    let mut s: Form\n    G(ref s)\n}\n", "empty"},
		{"empty test and refinement", "fn F(set: bool) Form {\n    let mut s: Form\n    if set {\n        s = Form.Dot\n    }\n    if s is empty {\n        return Form.Dot\n    }\n    return s\n}\n", ""},
		{"empty test on a non-union", "fn F(n: int) bool {\n    if n is empty {\n        return true\n    }\n    return false\n}\n", "empty"},
		{"variant tests", "fn F(s: Form) bool {\n    return s is Line || s is Form.Rect || s is not Dot\n}\n", ""},
		{"unknown variant in a test", "fn F(s: Form) bool {\n    return s is Oval\n}\n", "Oval"},
		{"unknown variant in match", "fn F(s: Form) int {\n    return match s {\n        Form.Oval => 1\n        _ => 2\n    }\n}\n", "Oval"},
		{"non-exhaustive", "fn F(s: Form) int {\n    return match s {\n        Dot => 1\n        Line(_) => 2\n    }\n}\n", "Rect"},
		{"duplicate arm", "fn F(s: Form) int {\n    return match s {\n        Dot => 1\n        Dot => 2\n        _ => 3\n    }\n}\n", "Dot"},
		{"reachable empty must be covered", "fn F(set: bool) int {\n    let mut s: Form\n    if set {\n        s = Form.Dot\n    }\n    return match s {\n        Dot => 1\n        Line(_) => 2\n        Rect { w } => w\n    }\n}\n", "empty"},
		{"wildcard covers empty", "fn F(set: bool) int {\n    let mut s: Form\n    if set {\n        s = Form.Dot\n    }\n    return match s {\n        Dot => 1\n        _ => 2\n    }\n}\n", ""},
		{"partial and renamed fields", "fn F(s: Form) int {\n    return match s {\n        Rect { w: wide } => wide\n        _ => 2\n    }\n}\n", ""},
		{"unknown pattern field", "fn F(s: Form) int {\n    return match s {\n        Rect { d } => d\n        _ => 2\n    }\n}\n", "field d"},
		{"duplicate pattern field", "fn F(s: Form) int {\n    return match s {\n        Rect { w, w } => w\n        _ => 2\n    }\n}\n", "more than once"},
		{"borrowed fields", "fn F(s: ref mut Form) void {\n    match s {\n        Rect { w: ref left, h: ref mut top } => {\n            *top += *left\n        }\n        _ => {\n        }\n    }\n}\n", ""},
		{"mutable borrow of a shared subject", "fn F() void {\n    let s := Form.Dot\n    match s {\n        Rect { h: ref mut top } => {\n            *top += 1\n        }\n        _ => {\n        }\n    }\n}\n", "mut"},
		{"hidden partial move", "fn F(b: ref Boxed) int {\n    return match b {\n        Pair { a } => a.id\n        _ => 0\n    }\n}\n", "move"},
		{"moved is not empty", "fn F() bool {\n    let mut b := Boxed.Nothing\n    let c :<- b\n    discard c\n    if b is empty {\n        return true\n    }\n    return false\n}\n", "moved"},
		{"equality", "fn F(a: Form, b: Form) bool {\n    return a == b\n}\n", ""},
		{"copy", "fn F(a: Form) Form {\n    let b := a\n    discard b\n    return a\n}\n", ""},
		{"owned payload is not copied", "fn F(a: ref Boxed) Boxed {\n    let b := a\n    return b\n}\n", "Boxed"},
		{"nested union", "type V struct {\n    n: int,\n}\nimpl V {\n    type Part union { Wheel, Door(int) }\n    fn First() Part {\n        return Part.Door(1)\n    }\n}\nfn F() V.Part {\n    return V.Part.Wheel\n}\n", ""},
		{"tag as an integer", "fn F(s: Form) int {\n    return int(s)\n}\n", "Form"},
	})
}
