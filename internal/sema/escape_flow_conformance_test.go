package sema

import "testing"

// TestEscapeFlowConformance follows references through elements, slices,
// aliases, aggregates, dynamic arrays, calls, payloads, rebinding, replacement,
// moves and loops to the return that may let them escape.
// Rules: rules/analysis/escape_analysis.md — §§ 5, 9-10; rules/memory/lifetime_analysis.md — §§ 11, 14, 28;
// rules/memory/references.md — § 7.
func TestEscapeFlowConformance(t *testing.T) {
	prelude := `
type View struct { R: ref int }
type Deep struct { V: View, N: int }
type Many struct { Items: View[2] }
type Pick union {
	One(ref int)
	Two
}
fn Note(v: int) int { return v }
fn Keep(p: ref int) ref int { return p }
fn Wrap(p: ref int) View { return View{R: p} }
fn Sub(p: ref int[]) ref int[] { return ref p[1..] }
`
	const esc = "reference to local"
	fn := func(body string) string {
		return "fn F(p: ref int, b: bool) ref int {\n\tlet x := 1\n\tdiscard Note(x)\n\tif b { discard Note(2) }\n" + body + "\n}"
	}
	fs := func(body string) string {
		return "fn F(p: ref int[], i: int) ref int[] {\n\tlet x := [1, 2, 3]\n\tdiscard Note(i + x[0] + p[0])\n" + body + "\n}"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"indexed local", fn("\tlet a := [View{R: ref x}, View{R: p}]\n\treturn a[0].R"), esc},
		{"indexed parameter", fn("\tlet a := [View{R: ref x}, View{R: p}]\n\treturn a[1].R"), ""},
		{"dynamic index", "fn F(p: ref int, i: int) ref int {\n\tlet x := 1\n\tlet a := [View{R: ref x}, View{R: p}]\n\treturn a[i].R\n}", esc},
		{"deep field", fn("\tlet d := Deep{V: View{R: ref x}, N: 1}\n\treturn d.V.R"), esc},
		{"deep field parameter", fn("\tlet d := Deep{V: View{R: p}, N: 1}\n\treturn d.V.R"), ""},
		{"alias", fn("\tlet r := ref x\n\tlet s := r\n\treturn s"), esc},
		{"alias through call", fn("\tlet r := Keep(ref x)\n\tdiscard Note(*p)\n\treturn Keep(r)"), esc},
		{"wrapped by call", fn("\tlet v := Wrap(ref x)\n\tlet w := Deep{V: <-v, N: 1}\n\treturn w.V.R"), esc},
		{"slice of local", fs("\tlet s := ref x[..]\n\tlet t := ref s[1..]\n\treturn t"), esc},
		{"slice by call", fs("\treturn Sub(Sub(ref x[..]))"), esc},
		{"slice of parameter", fs("\tlet t := ref p[1..]\n\treturn Sub(t)"), ""},
		{"list element", fn("\tlet mut l: View[] := []\n\ttry l.Append(View{R: ref x}) { Err(_) => { return p } }\n\treturn l[0].R"), esc},
		{"list element parameter", fn("\tlet mut l: View[] := []\n\ttry l.Append(View{R: p}) { Err(_) => { return p } }\n\treturn l[0].R"), ""},
		{"list literal", fn("\tlet mut l: View[] := []\n\ttry l.Append(View{R: ref x}) { Err(_) => { return p } }\n\treturn l[0].R"), esc},
		{"list store", fn("\tlet mut l: View[] := []\n\ttry l.Append(View{R: p}) { Err(_) => { return p } }\n\tl[0] = View{R: ref x}\n\treturn l[0].R"), esc},
		{"list iterated", fn("\tlet mut l: View[] := []\n\ttry l.Append(View{R: ref x}) { Err(_) => { return p } }\n\tfor v in l { return v.R }\n\treturn p"), esc},
		{"list moved", fn("\tlet mut l: View[] := []\n\ttry l.Append(View{R: ref x}) { Err(_) => { return p } }\n\tlet m :<- l\n\treturn m[0].R"), esc},
		{"list in struct", "type Bag struct { L: View[] }\n" + fn("\tlet mut l: View[] := []\n\ttry l.Append(View{R: ref x}) { Err(_) => { return p } }\n\tlet g := Bag{L: <-l}\n\treturn g.L[0].R"), esc},
		{"array in struct", fn("\tlet m := Many{Items: [View{R: p}, View{R: ref x}]}\n\treturn m.Items[1].R"), esc},
		{"array in struct parameter", fn("\tlet m := Many{Items: [View{R: p}, View{R: ref x}]}\n\treturn m.Items[0].R"), ""},
		{"rebound to local", fn("\tlet mut r := p\n\tr = ref x\n\treturn r"), esc},
		{"rebound away", fn("\tlet mut r := ref x\n\tr = p\n\treturn r"), ""},
		{"rebound on one path", fn("\tlet mut r := p\n\tif b { r = ref x }\n\treturn r"), esc},
		{"rebound in loop", "fn F(p: ref int, n: int) ref int {\n\tlet x := 1\n\tlet mut r := p\n\tfor i in 0..n { if i > 1 { r = ref x } }\n\treturn r\n}", esc},
		{"loop chain", "fn F(p: ref int, n: int) ref int {\n\tlet x := 1\n\tlet mut r := p\n\tlet mut s := p\n\tfor i in 0..n { if i > 5 { break } r = s s = ref x }\n\treturn r\n}", esc},
		{"loop chain three", "fn F(p: ref int, n: int) ref int {\n\tlet x := 1\n\tlet mut r := p\n\tlet mut s := p\n\tlet mut q := p\n\tfor i in 0..n { if i > 5 { continue } r = s s = q q = ref x }\n\treturn r\n}", esc},
		{"loop chain aggregate", "fn F(p: ref int, n: int) ref int {\n\tlet x := 1\n\tlet mut r := View{R: p}\n\tlet mut s := View{R: p}\n\tlet mut i := 0\n\twhile i < n { i += 1 r = View{R: s.R} s = View{R: ref x} }\n\treturn r.R\n}", esc},
		{"field replaced", fn("\tlet mut v := View{R: ref x}\n\tv.R = p\n\treturn v.R"), ""},
		{"field replaced by local", fn("\tlet mut v := View{R: p}\n\tv.R = ref x\n\treturn v.R"), esc},
		{"whole replaced", fn("\tlet mut d := Deep{V: View{R: ref x}, N: 1}\n\td.V = View{R: p}\n\treturn d.V.R"), ""},
		{"element replaced", fn("\tlet mut a := [View{R: ref x}, View{R: ref x}]\n\ta[0] = View{R: p}\n\treturn a[0].R"), ""},
		{"other element replaced", fn("\tlet mut a := [View{R: ref x}, View{R: ref x}]\n\ta[0] = View{R: p}\n\treturn a[1].R"), esc},
		{"moved out", fn("\tlet v := View{R: ref x}\n\tlet w :<- v\n\treturn w.R"), esc},
		{"union", fn("\tlet u := Pick.One(ref x)\n\treturn match u {\n\t\tOne(r) => r\n\t\tTwo => p\n\t}"), esc},
		{"union parameter", fn("\tlet u := Pick.One(p)\n\treturn match u {\n\t\tOne(r) => r\n\t\tTwo => p\n\t}"), ""},
		{"union replaced", fn("\tlet mut u := Pick.One(ref x)\n\tu = Pick.One(p)\n\treturn match u {\n\t\tOne(r) => r\n\t\tTwo => p\n\t}"), ""},
		{"swap", fn("\tlet mut r := p\n\tlet mut s := ref x\n\tlet t := r\n\tr = s\n\ts = t\n\treturn s"), ""},
		{"swap wrong", fn("\tlet mut r := p\n\tlet mut s := ref x\n\tlet t := r\n\tr = s\n\ts = t\n\tdiscard s\n\treturn r"), esc},
		{"call result", fn("\tlet r := Keep(ref x)\n\tdiscard Note(*p)\n\treturn r"), esc},
		{"call direct", fn("\tdiscard Note(*p)\n\treturn Keep(ref x)"), esc},
		{"call nested", fn("\tdiscard Note(*p)\n\treturn Keep(Keep(ref x))"), esc},
		{"call of alias", fn("\tlet r := ref x\n\tdiscard Note(*p)\n\treturn Keep(r)"), esc},
		{"call aggregate", fn("\tdiscard Note(*p)\n\treturn Keep(Wrap(ref x).R)"), esc},
		{"slice call one", fs("\treturn Sub(ref x[..])"), esc},
		{"slice call named", fs("\tlet s := Sub(ref x[..])\n\treturn s"), esc},
		{"slice call named arg", fs("\tlet s := ref x[..]\n\treturn Sub(s)"), esc},
		{"slice call twice named", fs("\tlet s := Sub(ref x[..])\n\treturn Sub(s)"), esc},
		{"option match", fn("\tlet u: Option[ref int] := Some(ref x)\n\treturn match u {\n\t\tSome(r) => r\n\t\tNone => p\n\t}"), esc},
		{"union match named", fn("\tlet u := Pick.One(ref x)\n\tlet q := match u {\n\t\tOne(r) => r\n\t\tTwo => p\n\t}\n\treturn q"), esc},
		{"union match block", fn("\tlet u := Pick.One(ref x)\n\tmatch u {\n\t\tOne(r) => { return r }\n\t\tTwo => {}\n\t}\n\treturn p"), esc},
		{"union unknown variant", fn("\tlet mut u := Pick.Two\n\tif b { u = Pick.One(ref x) }\n\treturn match u {\n\t\tOne(r) => r\n\t\tTwo => p\n\t}"), esc},
	})
}
