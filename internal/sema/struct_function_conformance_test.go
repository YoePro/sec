package sema

import "testing"

// One case for every required struct diagnostic and frontend test.
// Rules: rules/declarations/struct.md — §§ 19–22.
func TestStructRulebookConformance(t *testing.T) {
	checkConformance(t, `
type Handle struct {
    id: int,
}
impl Handle {
    free {
    }
}
type Point struct {
    x: int,
    y: int,
}
type Speed int range 1..9
type Line struct {
    from: Point,
    to:   Point,
    name: string,
}
type View struct {
    r: ref int,
    n: int,
}
type Owner2 struct {
    h: Handle,
    n: int,
}
`, []conformanceCase{
		{"empty and trailing comma", "type A struct {}\ntype B struct { x: int, }\nfn F() void {\n    let a := A{}\n    let b := B{ x: 1, }\n    discard a\n    discard b\n}\n", ""},
		{"unknown field type", "type A struct { x: Missing }\n", "Missing"},
		{"duplicate field", "type A struct { x: int, x: int }\n", "duplicate"},
		{"malformed field", "type A struct { x int }\n", "':'"},
		{"missing separator", "type A struct {\n    x: int\n    y: int\n}\n", "expected ',' or '}' after struct field"},
		{"valid tag", "type A struct { x: int `json:\"x\"` }\n", ""},
		{"invalid tag", "type A struct { x: int `json:x` }\n", "tag"},
		{"unknown literal field", "fn F() Point {\n    return Point{ z: 1 }\n}\n", "unknown field \"z\" in struct Point"},
		{"duplicate literal field", "fn F() Point {\n    return Point{ x: 1, x: 2 }\n}\n", "duplicate"},
		{"incompatible initializer", "fn F() Point {\n    return Point{ x: true }\n}\n", "bool"},
		{"partial, empty and nested defaults", "fn F() void {\n    let a := Point{ x: 1 }\n    let b := Point{}\n    let c := Line{ name: \"a\" }\n    discard a\n    discard b\n    discard c\n}\n", ""},
		{"omitted nondefaultable field", "fn F() void {\n    let v := View{ n: 1 }\n    discard v\n}\n", "field \"r\" in struct View has no default value"},
		{"constrained field default", "type A struct { s: Speed }\nfn F() void {\n    let a := A{}\n    discard a\n}\n", ""},
		{"constrained field with a value", "type A struct { s: Speed }\nfn F() A {\n    return A{ s: 4 }\n}\n", ""},
		{"spread", "fn F(p: Point) Point {\n    return Point{\n        p...\n        x: 3\n    }\n}\n", ""},
		{"invalid spread source", "fn F(p: Handle) Point {\n    return Point{\n        p...\n    }\n}\n", "spread"},
		{"copyable struct", "fn F(p: Point) Point {\n    let q := p\n    discard q\n    return p\n}\n", ""},
		{"owned field makes the struct move-only", "fn F() void {\n    let a := Owner2{ h: Handle{ id: 1 }, n: 2 }\n    let b := a\n    discard b\n}\n", "move"},
		{"field move leaves the sibling", "fn F() int {\n    let mut a := Owner2{ h: Handle{ id: 1 }, n: 2 }\n    let h :<- a.h\n    discard h\n    return a.n\n}\n", ""},
		{"use of a moved field", "fn F() int {\n    let mut a := Owner2{ h: Handle{ id: 1 }, n: 2 }\n    let h :<- a.h\n    discard h\n    return a.h.id\n}\n", "a.h"},
		{"field borrow", "fn G(n: ref mut int) void {\n    *n = 4\n}\nfn F() int {\n    let mut p := Point{}\n    G(ref mut p.x)\n    return p.x\n}\n", ""},
		{"noCopy", "@noCopy\ntype N struct { n: int }\nfn F() void {\n    let a := N{ n: 1 }\n    let b := a\n    discard b\n}\n", "N value a cannot be copied"},
		{"equality", "fn F(a: Line, b: Line) bool {\n    return a == b\n}\n", ""},
		{"equality of a field without equality", "type A struct { f: fn(int) int }\nfn F(a: ref A, b: ref A) bool {\n    return *a == *b\n}\n", "cannot compare A and A"},
		{"assignment to an immutable binding", "fn F() void {\n    let p := Point{}\n    p.x = 1\n}\n", "immutable"},
		{"assignment of another type", "fn F() void {\n    let mut p := Point{}\n    p.x = true\n}\n", "bool"},
		{"recursion by value", "type A struct { a: B }\ntype B struct { b: A }\n", "recursive"},
		{"recursion through an owner", "type A struct { a: Option[Owner[A]] }\n", ""},
		{"ordinary struct at the C boundary", "unsafe extern \"C\" fn take(p: Point) void\n", "Point"},
	})
}

// One case for every diagnostic functions.md § 44 lists, in its own words.
// Rules: rules/declarations/functions.md — §§ 41, 42, 44.
func TestFunctionRulebookConformance(t *testing.T) {
	checkConformance(t, `
type Handle struct {
    id: int,
}
impl Handle {
    free {
    }
}
`, []conformanceCase{
		{"no return type", "fn Calculate() {\n}\n", "function Calculate must declare an explicit return type"},
		{"no body", "fn Calculate() int\n", "Unimplemented function Calculate"},
		{"duplicate parameter", "fn F(value: int, value: int) void {\n}\n", "duplicate parameter \"value\""},
		{"missing return", "fn Calculate() int {\n}\n", "function Calculate must return int"},
		{"wrong return type", "fn Calculate() int {\n    return true\n}\n", "function Calculate must return int, got bool"},
		{"value from void", "fn Notify() void {\n    return 1\n}\n", "return value is not permitted from void function Notify"},
		{"several return values", "fn F() int {\n    return 1, 2\n}\n", "return takes one value"},
		{"no overload", "fn Process(n: int) void {\n}\nfn Process(s: string) void {\n}\nfn F() void {\n    Process(true)\n}\n", "no matching overload for Process"},
		{"ambiguous call", "fn Process(a: int8) void {\n}\nfn Process(a: int16) void {\n}\nfn F() void {\n    Process(1)\n}\n", "ambiguous call to Process"},
		{"overloads by mode only", "fn P(h: Handle) void {\n}\nfn P(->h: Handle) void {\n}\n", "function overloads cannot differ only by consuming parameter mode"},
		{"consuming ref", "fn P(->h: ref Handle) void {\n}\n", "consuming parameter cannot use ref type"},
		{"consuming ref mut", "fn P(->h: ref mut Handle) void {\n}\n", "consuming parameter cannot use ref mut type"},
		{"consuming variadic", "fn P(->h: ...int) void {\n}\n", "consuming variadic parameters are not supported"},
		{"variadic not last", "fn P(h: ...int, n: int) void {\n}\n", "variadic parameter must be last"},
		{"two variadics", "fn P(h: ...int, n: ...int) void {\n}\n", "function may declare only one variadic parameter"},
		{"pack mutation", "fn P(values: ...int) void {\n    values[0] = 1\n}\n", "cannot mutate variadic parameter pack"},
		{"pack escape", "fn P(values: ...int) void {\n    let kept := values\n    discard kept\n}\n", "variadic parameter pack cannot escape this call"},
		{"move out of a pack", "fn P(values: ...Handle) void {\n    let h :<- values[0]\n    discard h\n}\n", "cannot move element out of variadic parameter pack"},
		{"spread of owned elements", "fn P(values: ...Handle) void {\n}\nfn F(all: ref Handle[2]) void {\n    P(all...)\n}\n", "would require unsupported consuming element reads"},
		{"valid modes", "fn P(->h: Handle, n: ref int, values: ...int) int {\n    return h.id + *n + values[0]\n}\nfn F() int {\n    let h := Handle{ id: 1 }\n    let n := 2\n    return P(<-h, ref n, 3, 4)\n}\n", ""},
		{"argument used after a move", "fn P(->h: Handle) void {\n}\nfn F() int {\n    let h := Handle{ id: 1 }\n    P(<-h)\n    return h.id\n}\n", "value h was consumed by call"},
		{"recursion", "fn Even(n: int) bool {\n    if n == 0 {\n        return true\n    }\n    return Odd(n - 1)\n}\nfn Odd(n: int) bool {\n    if n == 0 {\n        return false\n    }\n    return Even(n - 1)\n}\n", ""},
	})
}
