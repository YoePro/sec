package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Obligations of a raw-to-safe conversion that the compiler can disprove are
// errors inside unsafe; the rest stay the caller's responsibility.
// Rules: rules/memory/raw_pointers.md §§ 18(4)-(5), 18A(4)-(6), 23(7), 24(7);
// rules/memory/reference_model.md § 51.
func TestRawToSafeReferenceConformance(t *testing.T) {
	prelude := `type Pair struct {
    A: int,
    B: int,
}
@noCopy
type Token struct {
    N: int,
}
`
	checkConformance(t, prelude, []conformanceCase{
		{"unknown pointer returned", `fn F(p: RawPtr[int]) ref int {
    unsafe {
        return p.AsRef
    }
}`, ""},
		{"return reference to local", `fn F() ref int {
    let mut x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        return p.AsRef
    }
}`, "x"},
		{"return bound reference to local", `fn F() ref int {
    let mut x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        let r := p.AsRef
        return r
    }
}`, "x"},
		{"direct conversion returned", `fn F() ref int {
    let mut x := 1
    unsafe {
        return x.Ptr.AsRef
    }
}`, "x"},
		{"reference outlives inner block", `fn F(q: ref int) int {
    let mut r := q
    unsafe {
        let x := 1
        let p: RawPtr[int] := x.Ptr
        r = p.AsRef
    }
    return *r
}`, "x"},
		{"write origin while shared", `fn F() int {
    let mut x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        let r := p.AsRef
        x = 2
        return *r
    }
}`, "borrow"},
		{"write origin after last use", `fn F() int {
    let mut x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        let r := p.AsRef
        let y := *r
        x = 2
        return y + x
    }
}`, ""},
		{"read origin while mutable", `fn F() int {
    let mut x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        let r := p.AsRefMut
        let y := x
        *r = 3
        return y
    }
}`, "borrow"},
		{"two mutable references", `fn F() int {
    let mut x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        let a := p.AsRefMut
        let b := p.AsRefMut
        *a = 1
        *b = 2
    }
    return x
}`, "borrow"},
		{"two mutable via copies", `fn F() int {
    let mut x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        let q := p
        let a := p.AsRefMut
        let b := q.AsRefMut
        *a = 1
        *b = 2
    }
    return x
}`, "borrow"},
		{"mutable after shared ended", `fn F() int {
    let mut x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        let a := p.AsRef
        let v := *a
        let b := p.AsRefMut
        *b = v
    }
    return x
}`, ""},
		{"disjoint fields", `fn F() int {
    let mut x := Pair { A: 1, B: 2 }
    unsafe {
        let p: RawPtr[int] := x.A.Ptr
        let q: RawPtr[int] := x.B.Ptr
        let a := p.AsRefMut
        let b := q.AsRefMut
        *a = 1
        *b = 2
    }
    return x.A
}`, ""},
		{"move origin while referenced", `fn Eat(t: Token) void {
    discard t
}
fn F() int {
    let x := Token { N: 1 }
    unsafe {
        let p: RawPtr[Token] := x.Ptr
        let r := p.AsRef
        Eat(<-x)
        return r.N
    }
}`, "borrow"},
		{"mutable from immutable local", `fn F() void {
    let x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        let r := p.AsRefMut
        *r = 2
    }
}`, "x"},
		{"mutable from shared reference", `fn F(q: ref int) void {
    unsafe {
        let p: RawPtr[int] := q.Ptr
        let r := p.AsRefMut
        *r = 2
    }
}`, "q"},
		{"mutable from mutable reference", `fn F(q: ref mut int) void {
    unsafe {
        let p: RawPtr[int] := q.Ptr
        let r := p.AsRefMut
        *r = 2
    }
}`, ""},
		{"returned from reference parameter", `fn F(q: ref int) ref int {
    unsafe {
        let p: RawPtr[int] := q.Ptr
        return p.AsRef
    }
}`, ""},
		{"zero address", `fn F() int {
    unsafe {
        let p := RawPtr[int](uint(0))
        let r := p.AsRef
        return *r
    }
}`, "null"},
		{"aligned constant address", `fn F() int {
    unsafe {
        let p := RawPtr[int](uint(4096))
        let r := p.AsRef
        return *r
    }
}`, ""},
		{"stored in struct and returned", `type Holder struct {
    R: ref int,
}
fn F() Holder {
    let mut x := 1
    unsafe {
        let p: RawPtr[int] := x.Ptr
        return Holder { R: p.AsRef }
    }
}`, "x"},
		{"ordinary borrow ends inside unsafe", `fn F() int {
    let mut x := 1
    unsafe {
        let a := ref x
        let v := *a
        let b := ref mut x
        *b = v
    }
    return x
}`, ""},
		{"borrow used after the unsafe block", `fn F() int {
    let mut x := 1
    let a := ref x
    unsafe {
        let v := *a
        x = v
    }
    return *a
}`, "borrow"},
		{"borrow in an unsafe block of a loop", `fn F() int {
    let mut x := 1
    let a := ref x
    for i in 0..2 {
        unsafe {
            let v := *a
            x = v + i
        }
    }
    return x
}`, "borrow"},
		{"write through a borrowed direct pointer", `fn F() int {
    let mut x := 1
    let a := ref x
    unsafe {
        let b := x.Ptr.AsRefMut
        *b = 2
    }
    return *a
}`, "borrow"},
	})
}

// A constant address is checked against the target's alignment of the pointee,
// for typed access and for reference formation.
// Rules: rules/memory/raw_pointers.md §§ 11-13, 18(5), 34(2).
func TestMisalignedRawAddressIsRejected(t *testing.T) {
	body := func(address, pointee, use string) string {
		return "module main\nfn F() void {\n    unsafe {\n        let p := RawPtr[" + pointee + "](uint(" + address + "))\n        " + use + "\n    }\n}\n"
	}
	for _, test := range []struct {
		name, address, pointee, use string
		misaligned                  bool
	}{
		{"read", "4097", "int32", "discard p.Read()", true},
		{"write", "4098", "int32", "p.Write(1)", true},
		{"volatile read", "4099", "uint32", "discard p.VolatileRead()", true},
		{"volatile write", "4097", "uint32", "p.VolatileWrite(uint32(1))", true},
		{"shared reference", "4100", "int64", "discard *p.AsRef", true},
		{"mutable reference", "4100", "int64", "let r := p.AsRefMut\n        *r = 1", true},
		{"moved to a misaligned address", "4096", "byte", "let q := RawPtr[int32](p.AddBytes(2))\n        discard q.Read()", true},
		{"moved by elements", "4096", "int32", "discard p.Offset(3).Read()", false},
		{"copied pointer", "4097", "int32", "let q := p\n        discard q.Read()", true},
		{"aligned", "4100", "int32", "discard p.Read()", false},
		{"bytes", "4097", "byte", "discard p.Read()", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, errs := analyzeLayoutModifiers(t, body(test.address, test.pointee, test.use))
			found := layoutDiagnostics(errs, diagnostics.RawPointerMisaligned)
			if want := map[bool]int{true: 1}[test.misaligned]; len(errs) != want || len(found) != want {
				t.Fatalf("got %v, want misaligned=%v", errs, test.misaligned)
			}
		})
	}
}

// What is known about an address follows it through copies, conversions and
// arithmetic, and a contradiction is an error inside unsafe.
// Rules: rules/memory/raw_pointers.md §§ 14-15, 18(5), 24(3)-(7), 34(2).
func TestRawAddressKnowledgeConformance(t *testing.T) {
	inUnsafe := func(setup, body string) string {
		return "fn F(n: int, other: RawPtr[int], arena: ref mut Arena) Result[int, AllocationError] {\n    " + setup + "\n    unsafe {\n        " + strings.ReplaceAll(body, "\n", "\n        ") + "\n    }\n    discard n\n    discard other\n    discard arena\n    return Ok(0)\n}"
	}
	array := "let mut a: int[4] := [1, 2, 3, 4]"
	checkConformance(t, "@noCopy\ntype Token struct {\n    N: int,\n}\n", []conformanceCase{
		{"last element", inUnsafe(array, "let p := a[0].Ptr\nlet q := p.Offset(3)\ndiscard q.Read()"), ""},
		{"one past the end is computed only", inUnsafe(array, "let p := a[0].Ptr\nlet q := p.Offset(4)\ndiscard q.Difference(p)"), ""},
		{"read past the end", inUnsafe(array, "let p := a[0].Ptr\nlet q := p.Offset(4)\ndiscard q.Read()"), "outside its storage"},
		{"write before the start", inUnsafe(array, "let p := a[1].Ptr\nlet q := p.Offset(-2)\nq.Write(1)"), "outside its storage"},
		{"chained offsets", inUnsafe(array, "let p := a[3].Ptr.Offset(2).Offset(-1)\ndiscard p.Read()"), "outside its storage"},
		{"back inside", inUnsafe(array, "let p := a[3].Ptr.Offset(2).Offset(-2)\ndiscard p.Read()"), ""},
		{"array pointer is its first element", inUnsafe(array, "let p := a.Ptr.Offset(3)\ndiscard p.Read()"), ""},
		{"array pointer past the end", inUnsafe(array, "let p := a.Ptr.Offset(4)\ndiscard p.Read()"), "outside its storage"},
		{"array pointer borrows one element", inUnsafe(array, "let r := a.Ptr.Offset(1).AsRef\na[2] = 1\ndiscard *r"), ""},
		{"array pointer borrows the written element", inUnsafe(array, "let r := a.Ptr.Offset(2).AsRef\na[2] = 1\ndiscard *r"), "borrow"},
		{"bytes of a string", inUnsafe("let s := \"abc\"", "discard s.Ptr.Offset(1).Read()"), ""},
		{"elements of a dynamic array", inUnsafe("let mut d: int[]", "discard d.Ptr.Offset(n).Read()"), ""},
		{"elements of a slice", inUnsafe(array+"\n    let s := ref a[..]", "discard s.Ptr.Offset(2).Read()"), ""},
		{"next to a variable", inUnsafe("let mut x := 1", "let p := x.Ptr.Offset(1)\ndiscard p.AsRef"), "outside its storage"},
		{"next to a field is the caller's", "type P struct {\n    A: int,\n    B: int,\n}\n" + inUnsafe("let mut x := P { A: 1, B: 2 }", "let p := x.A.Ptr.Offset(1)\ndiscard p.Read()"), ""},
		{"dynamic offset", inUnsafe(array, "let p := a[0].Ptr.Offset(n)\ndiscard p.Read()"), ""},
		{"dynamic offset keeps the array borrowed", inUnsafe(array, "let r := a[0].Ptr.Offset(n).AsRef\na[2] = 1\ndiscard *r"), "borrow"},
		{"offset to another element", inUnsafe(array, "let r := a[0].Ptr.Offset(1).AsRef\na[2] = 1\ndiscard *r"), ""},
		{"offset to the written element", inUnsafe(array, "let r := a[0].Ptr.Offset(2).AsRef\na[2] = 1\ndiscard *r"), "borrow"},
		{"dynamic index", inUnsafe(array+"\n    if n < 0 || n > 3 {\n        return Ok(0)\n    }", "let r := a[n].Ptr.AsRef\na[2] = 1\ndiscard *r"), "borrow"},
		{"never changed mutable pointer", inUnsafe("let mut x := 1", "let mut p := x.Ptr\nlet r := p.AsRef\nx = 2\ndiscard *r"), "borrow"},
		{"changed mutable pointer is the caller's", inUnsafe("let mut x := 1", "let mut p := x.Ptr\np = other\nlet r := p.AsRef\nx = 2\ndiscard *r"), ""},
		{"reinterpreted bytes of a moved value", inUnsafe("let t := Token { N: 1 }", "let p := RawPtr[byte](t.Ptr)\ndiscard t\ndiscard p.Read()"), "no longer holds"},
		{"bytes inside a variable", inUnsafe("let mut x := 1", "let p := RawPtr[byte](x.Ptr).AddBytes(3)\ndiscard p.Read()"), ""},
		{"offset from null", inUnsafe("", "let p: RawPtr[int] := null\ndiscard p.Offset(0).Read()"), "null"},
		{"Arena storage", inUnsafe("", "let r := try arena.New[int]()\nlet p := r.Ptr\ndiscard p.Read()"), ""},
		{"Arena reset", inUnsafe("", "let r := try arena.New[int]()\nlet p := r.Ptr\narena.Reset()\ndiscard p.Read()"), "Arena storage that has ended"},
		{"Arena reset before AsRef", inUnsafe("", "let r := try arena.New[int]()\nlet p := r.Ptr\narena.Reset()\ndiscard p.AsRef"), "Arena storage that has ended"},
	})
}

// Arithmetic on a constant address may not leave the target's address range.
// Rules: rules/memory/raw_pointers.md § 15(1)-(2), (5).
func TestRawAddressArithmeticRange(t *testing.T) {
	for source, want := range map[string]string{
		"RawPtr[int32](uint(8)).Offset(-3)":                    "outside the target's 64-bit address range",
		"RawPtr[int32](uint(8)).Offset(-1)":                    "",
		"RawPtr[byte](uint(18446744073709551615)).AddBytes(1)": "outside the target's 64-bit address range",
		"RawPtr[int64](uint(18446744073709551608)).Offset(1)":  "outside the target's 64-bit address range",
		"RawPtr[byte](uint(18446744073709551614)).AddBytes(1)": "",
	} {
		_, errs := analyzeLayoutModifiers(t, "module main\nfn F() void {\n    unsafe {\n        discard "+source+"\n    }\n}\n")
		if want == "" && len(errs) != 0 || want != "" && (len(errs) != 1 || !strings.Contains(errs[0].Message, want)) {
			t.Errorf("%s: %v", source, errs)
		}
	}
}

// What is known about an address follows it through functions, fields and
// elements; a different address on another path proves nothing.
// Rules: rules/memory/raw_pointers.md §§ 18(5), 22(6), 24(3)-(7);
// rules/memory/unsafe.md §§ 21(3)-(5), 22(4); rules/memory/lifetime_analysis.md § 28.
func TestRawAddressFlowConformance(t *testing.T) {
	prelude := `type View struct {
    Data: RawPtr[int],
    Next: RawPtr[int],
}
type Pair struct {
    A: int,
    B: int,
}
impl Pair {
    fn First() RawPtr[int] {
        unsafe {
            return self.A.Ptr
        }
    }
}
fn Address(r: ref int) RawPtr[int] {
    unsafe {
        return r.Ptr
    }
}
fn Same(p: RawPtr[int]) RawPtr[int] {
    return p
}
fn Twice(p: RawPtr[int]) RawPtr[int] {
    return Same(Same(p))
}
fn Either(p: RawPtr[int], q: RawPtr[int], first: bool) RawPtr[int] {
    if first {
        return p
    }
    return q
}
fn Nothing() RawPtr[int] {
    unsafe {
        return null
    }
}
fn Local() RawPtr[int] {
    let x := 1
    unsafe {
        return x.Ptr
    }
}
fn Copy(x: int) RawPtr[int] {
    unsafe {
        return x.Ptr
    }
}
fn Changed(p: RawPtr[int], q: RawPtr[int]) RawPtr[int] {
    p = q
    return p
}
`
	in := func(body string) string {
		return "fn F() int {\n    let mut x := 1\n    let mut y := 2\n    let mut c := Pair { A: 1, B: 2 }\n    c.A += 1\n    y += x\n    unsafe {\n        " + strings.ReplaceAll(body, "\n", "\n        ") + "\n    }\n    return y\n}"
	}
	conflict := "\nlet r := p.AsRef\nx = 2\ndiscard *r"
	checkConformance(t, prelude, []conformanceCase{
		{"address of a lent reference", in("let p := Address(ref x)" + conflict), "borrow"},
		{"other storage", in("let p := Address(ref y)" + conflict), ""},
		{"passed through", in("let p := Same(x.Ptr)" + conflict), "borrow"},
		{"passed through twice", in("let p := Twice(x.Ptr)" + conflict), "borrow"},
		{"same on both paths", in("let p := Either(x.Ptr, x.Ptr, y > 1)" + conflict), ""},
		{"changed parameter", in("let p := Changed(x.Ptr, y.Ptr)" + conflict), ""},
		{"method address", in("let p := c.First()\nlet r := p.AsRef\nc.A = 2\ndiscard *r"), "borrow"},
		{"method address of another field", in("let p := c.First()\nlet r := p.AsRef\nc.B = 2\ndiscard *r"), ""},
		{"callee declared later", in("let p := Later(ref x)"+conflict) + "\nfn Later(r: ref int) RawPtr[int] {\n    unsafe {\n        return r.Ptr\n    }\n}", "borrow"},
		{"recursive callee", in("let p := Down(x.Ptr, 3)"+conflict) + "\nfn Down(p: RawPtr[int], n: int) RawPtr[int] {\n    if n < 1 {\n        return p\n    }\n    return Down(p, n - 1)\n}", ""},
		{"returned null", in("discard Nothing().Read()"), "null"},
		{"returned null in a binding", in("let p := Nothing()\ndiscard p.Read()"), "null"},
		{"returned address of a local", in("let p := Local()\ndiscard p.Read()"), "ended when its function returned"},
		{"address of a local is not accessed", in("discard Local()"), ""},
		{"returned address of a value parameter", in("discard Same(Copy(1)).Read()"), "ended when its function returned"},
		{"field", in("let v := View { Data: x.Ptr, Next: null }\nlet r := v.Data.AsRef\nx = 2\ndiscard *r"), "borrow"},
		{"null field", in("let v := View { Data: x.Ptr, Next: null }\ndiscard v.Next.Read()"), "null"},
		{"field to a binding", in("let v := View { Data: x.Ptr, Next: null }\nlet p := v.Data" + conflict), "borrow"},
		{"field of a copied struct", in("let v := View { Data: x.Ptr, Next: null }\nlet w := v\ndiscard w.Next.Read()"), "null"},
		{"changed field", in("let mut v := View { Data: x.Ptr, Next: null }\nv.Next = y.Ptr\ndiscard v.Next.Read()"), ""},
		{"element", in("let v: RawPtr[int][2] := [x.Ptr, y.Ptr]\nlet r := v[0].AsRef\nx = 2\ndiscard *r"), "borrow"},
		{"other element", in("let v: RawPtr[int][2] := [x.Ptr, y.Ptr]\nlet r := v[1].AsRef\nx = 2\ndiscard *r"), ""},
		{"nested", in("let v := [View { Data: x.Ptr, Next: null }]\ndiscard v[0].Next.Read()"), "null"},
	})
}

// A method may replace a pointer its receiver stores.
// Rules: rules/memory/raw_pointers.md — § 24(3); rules/declarations/impl.md — § 8.
func TestStoredRawAddressAfterMethodCall(t *testing.T) {
	for _, test := range []struct {
		store      string
		misaligned bool
	}{
		{"discard p", true},
		{"s.P = p", false},
		{"s.Set(p)", false},
	} {
		_, errs := analyzeLayoutModifiers(t, `module main
type Slot struct { P: RawPtr[int32] }
impl Slot { fn Set(p: RawPtr[int32]) void { self.P = p } }
fn F(p: RawPtr[int32]) int32 {
    unsafe {
        let mut s := Slot { P: RawPtr[int32](uint(4097)) }
        `+test.store+`
        return s.P.Read()
    }
}
`)
		found := layoutDiagnostics(errs, diagnostics.RawPointerMisaligned)
		if want := map[bool]int{true: 1}[test.misaligned]; len(errs) != want || len(found) != want {
			t.Errorf("%s: got %v, want misaligned=%v", test.store, errs, test.misaligned)
		}
	}
}
