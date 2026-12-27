package sema

import "testing"

// stringViewPrelude declares the callables and holders the views pass through.
const stringViewPrelude = `module main
type Holder struct { view: StringView, n: int }
fn Mutate(value: ref mut string) void { *value = "new" }
fn All(text: ref string) StringView { return text[..] }
fn Pick(a: ref string, b: ref string, first: bool) StringView { if first { return a[..] }
    return b[..] }
fn Narrow(view: StringView) StringView { return view[0..<1] }
fn Hold(text: ref string) Holder { return Holder { view: text[..], n: 1 } }
fn Find(text: ref string, yes: bool) Option[StringView] { if yes { return Some(text[..]) }
    return None }
fn Try(text: ref string) Result[StringView, RangeError] { return Ok(try text[0..<1]) }
fn Same[T](value: T) T { return value }
fn Make() string { return "hello" }
fn Use(view: StringView) void { discard view.Len }
`

// stringViewErrors returns the error codes of one source built on the prelude.
func stringViewErrors(t *testing.T, source string) []string {
	t.Helper()
	_, errors := analyzeSourceWithAnalyzerRaw(t, stringViewPrelude+source+"\n")
	codes := []string{}
	for _, failure := range errors {
		codes = append(codes, failure.ID+" "+failure.Message)
	}
	return codes
}

// TestStringViewKeepsSourceBorrowed sends a view through every kind of holder
// and path. Its source may not change, move or end before the view's last use,
// and a view of storage the function owns may not leave it.
// Rules: rules/memory/borrowing.md — §§ 5.5, 12(7), 17; rules/memory/references.md
// — § 3.3(5)-(6); rules/memory/arena.md — references into a reset Arena.
func TestStringViewKeepsSourceBorrowed(t *testing.T) {
	for _, test := range []struct{ name, code, source string }{
		{"copied view", "S1162", "fn X() void {\n let mut t := \"text\"\n let v := t[..]\n let w := v\n t = \"new\"\n Use(w) }"},
		{"view from a call", "S1162", "fn X() void {\n let mut t := \"text\"\n let v := All(ref t)\n t = \"new\"\n Use(v) }"},
		{"view narrowed by a call", "S1162", "fn X() void {\n let mut t := \"text\"\n let v := Narrow(t[..])\n t = \"new\"\n Use(v) }"},
		{"one of two sources", "S1162", "fn X(c: bool) void {\n let mut t := \"text\"\n let u := \"keep\"\n let v := Pick(ref u, ref t, c)\n t = \"new\"\n Use(v) }"},
		{"branch join", "S1162", "fn X(c: bool) void {\n let mut t := \"text\"\n let u := \"keep\"\n let mut v := u[..]\n if c { v = t[..] }\n t = \"new\"\n Use(v) }"},
		{"match value", "S1162", "fn X(c: bool) void {\n let mut t := \"text\"\n let u := \"keep\"\n let v := match Find(ref t, c) { Some(found) => found\n None => u[..] }\n t = \"new\"\n Use(v) }"},
		{"struct field", "S1162", "fn X() void {\n let mut t := \"text\"\n let h := Holder { view: t[..], n: 1 }\n t = \"new\"\n Use(h.view) }"},
		{"struct from a call", "S1162", "fn X() void {\n let mut t := \"text\"\n let h := Hold(ref t)\n t = \"new\"\n Use(h.view) }"},
		{"copied struct", "S1162", "fn X() void {\n let mut t := \"text\"\n let h := Hold(ref t)\n let g := h\n t = \"new\"\n Use(g.view) }"},
		{"field replaced", "S1162", "fn X() void {\n let mut t := \"text\"\n let u := \"keep\"\n let mut h := Hold(ref u)\n h.view = t[..]\n t = \"new\"\n Use(h.view) }"},
		{"array element", "S1162", "fn X() void {\n let mut t := \"text\"\n let h := [t[..], t[0..<1]]\n t = \"new\"\n Use(h[1]) }"},
		{"option from a call", "S1162", "fn X(c: bool) void {\n let mut t := \"text\"\n let o := Find(ref t, c)\n t = \"new\"\n match o { Some(v) => Use(v)\n None => {} } }"},
		{"option payload", "S1162", "fn X() void {\n let mut t := \"text\"\n let o: Option[StringView] := Some(t[..])\n t = \"new\"\n match o { Some(v) => Use(v)\n None => {} } }"},
		{"unwrapped result", "S1162", "fn X() void {\n let mut t := \"text\"\n let v := try Try(ref t) { Err(_) => return }\n t = \"new\"\n Use(v) }"},
		{"range of a range", "S1162", "fn X() void {\n let mut t := \"text\"\n let v := t[..][0..<2]\n t = \"new\"\n Use(v) }"},
		{"generic call", "S1162", "fn X() void {\n let mut t := \"text\"\n let v := Same(t[..])\n t = \"new\"\n Use(v) }"},
		{"loop", "S1162", "fn X() void {\n let mut t := \"text\"\n let mut v := t[..]\n for _ in 0..<2 { discard v.Len\n t = \"new\"\n v = t[..] } }"},
		{"next iteration", "S1164", "fn X() void {\n let mut t := \"text\"\n let u := \"keep\"\n let mut v := u[..]\n for _ in 0..<2 { t = \"new\"\n discard v.Len\n v = t[..] } }"},
		{"closure capture", "S1162", "fn X() void {\n let mut t := \"text\"\n let v := t[..]\n let f := capture(v) fn() uint { return v.Len }\n t = \"new\"\n discard f() }"},
		{"deferred use", "S1162", "fn X() void {\n let mut t := \"text\"\n let v := t[..]\n defer { Use(v) }\n t = \"new\" }"},
		{"exclusive borrow", "S1160", "fn X() void {\n let mut t := \"text\"\n let v := t[..]\n Mutate(ref mut t)\n Use(v) }"},
		{"moved source", "S1163", "fn X() void {\n let t := Make()\n let v := t[..]\n let w :<- t\n Use(v)\n discard w }"},
		{"discarded source", "S1163", "fn X() void {\n let t := Make()\n let v := t[..]\n discard t\n Use(v) }"},
		{"inner scope", "S1129", "fn X(c: bool) void {\n let u := \"keep\"\n let mut v := u[..]\n if c { let t := Make()\n v = t[..] }\n Use(v) }"},
		{"function value", "S1162", "fn X() void {\n let f := All\n let mut t := \"text\"\n let v := f(ref t)\n t = \"new\"\n Use(v) }"},
		{"arena storage", "S1126", "fn X() void {\n let mut arena: Arena := Arena {}\n let r := try arena.New[string]() { Err(_) => return }\n *r = Make()\n let v := r[..]\n arena.Reset()\n Use(v) }"},
		{"returned struct", "S1128", "fn X() Holder { let t := Make()\n return Holder { view: t[..], n: 1 } }"},
		{"returned option", "S1128", "fn X() Option[StringView] { let t := Make()\n return Some(t[..]) }"},
		{"returned result", "S1128", "fn X() Result[StringView, RangeError] { let t := Make()\n return Ok(try t[0..<1]) }"},
		{"returned call", "S1128", "fn X() StringView { let t := Make()\n return All(ref t) }"},
		{"returned narrowed view", "S1128", "fn X() StringView { let t := Make()\n return Narrow(t[..]) }"},
		{"returned array", "S1128", "fn X() StringView[2] { let t := Make()\n return [t[..], t[..]] }"},
		{"returned closure", "S1128", "fn X() fn() uint { let t := Make()\n let v := t[..]\n return capture(v) fn() uint { return v.Len } }"},
		{"owned parameter", "S1128", "fn X(t: string) Holder { return Holder { view: t[..], n: 1 } }"},
		{"returned generic", "S1128", "fn X() StringView { let t := Make()\n return Same(t[..]) }"},
		{"reference parameter", "S1165", "fn X(out: ref mut StringView) void { let t := Make()\n *out = t[..] }"},
		{"field of a reference parameter", "S1129", "fn X(out: ref mut Holder) void { let t := Make()\n out.view = t[..] }"},
		{"static storage", "S1143", "static let mut S: Option[StringView] := None\nfn X() void { let t := Make()\n S = Some(t[..]) }"},
		{"receiver field", "S1162", "type W struct { text: string }\nimpl W { fn View() StringView { return self.text[..] } }\nfn X() void { let mut w := W { text: Make() }\n let v := w.View()\n w.text = \"new\"\n Use(v) }"},
	} {
		t.Run(test.name, func(t *testing.T) {
			codes := stringViewErrors(t, test.source)
			if len(codes) != 1 || codes[0][:len(test.code)] != test.code {
				t.Fatalf("errors = %v, want one %s", codes, test.code)
			}
		})
	}
}

// TestStringViewReleasesSourceAfterLastUse accepts the same holders and paths
// once nothing uses the view any more, and views the caller's storage backs.
// Rules: rules/memory/borrowing.md — §§ 5.5, 8.1(9); rules/memory/references.md
// — § 3.3(6).
func TestStringViewReleasesSourceAfterLastUse(t *testing.T) {
	for _, test := range []struct{ name, source string }{
		{"last use", "fn X() void {\n let mut t := \"text\"\n let v := t[..]\n Use(v)\n t = \"new\" }"},
		{"both paths", "fn X(c: bool) void {\n let mut t := \"text\"\n let mut v := t[..]\n if c { v = t[0..<2] }\n Use(v)\n t = \"new\" }"},
		{"struct", "fn X() void {\n let mut t := \"text\"\n let h := Hold(ref t)\n Use(h.view)\n t = \"new\" }"},
		{"array", "fn X() void {\n let mut t := \"text\"\n let h := [t[..], t[0..<1]]\n Use(h[1])\n t = \"new\" }"},
		{"option", "fn X(c: bool) void {\n let mut t := \"text\"\n let o := Find(ref t, c)\n match o { Some(v) => Use(v)\n None => {} }\n t = \"new\" }"},
		{"result", "fn X() void {\n let mut t := \"text\"\n let v := try Try(ref t) { Err(_) => return }\n Use(v)\n t = \"new\" }"},
		{"range of a range", "fn X() void {\n let mut t := \"text\"\n let v := t[..][0..<2][0..<1]\n Use(v)\n t = \"new\" }"},
		{"other source", "fn X(c: bool) void {\n let mut t := \"text\"\n discard t.Len\n let u := \"keep\"\n let v := Pick(ref u, ref u, c)\n t = \"new\"\n Use(v) }"},
		{"loop", "fn X() void {\n let mut t := \"text\"\n for _ in 0..<2 { let v := t[..]\n discard v.Len\n t = \"new\" } }"},
		{"temporary iterable", "fn X() void {\n for ch in Make() { discard ch } }"},
		{"replaced view", "fn X() void {\n let mut t := \"text\"\n let u := \"keep\"\n let mut v := t[..]\n v = u[..]\n t = \"new\"\n Use(v) }"},
		{"closure capture", "fn X() void {\n let mut t := \"text\"\n let v := t[..]\n let f := capture(v) fn() uint { return v.Len }\n discard f()\n t = \"new\" }"},
		{"arena storage", "fn X() void {\n let mut arena: Arena := Arena {}\n let r := try arena.New[string]() { Err(_) => return }\n *r = Make()\n let v := r[..]\n Use(v)\n arena.Reset() }"},
		{"returned struct", "fn X(t: ref string) Holder { return Holder { view: t[..][0..<1], n: 1 } }"},
		{"returned option", "fn X(v: StringView) Option[StringView] { return Some(v[..]) }"},
		{"receiver field", "type W struct { text: string }\nimpl W { fn View() StringView { return self.text[..] } }\nfn X() void { let mut w := W { text: Make() }\n let v := w.View()\n Use(v)\n w.text = \"new\" }"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if codes := stringViewErrors(t, test.source); len(codes) != 0 {
				t.Fatalf("errors = %v", codes)
			}
		})
	}
}

// TestStringViewNeedsLiveSource rejects a temporary as the source of a view,
// also where the surrounding call or loop would keep the temporary alive.
// Rules: rules/memory/borrowing.md — § 5.5(2).
func TestStringViewNeedsLiveSource(t *testing.T) {
	for _, body := range []string{
		"let view := Make()[..]\n Use(view)",
		"Use(Make()[..])",
		"for ch in Make()[0..<2] { discard ch }",
	} {
		codes := stringViewErrors(t, "fn X() void {\n "+body+" }")
		if len(codes) != 1 || codes[0][:5] != "S1200" {
			t.Errorf("%s: errors = %v, want one S1200", body, codes)
		}
	}
}

// TestMatchValueReferenceEndsAtLastUse lends a reference out of a match: its
// source is borrowed while the value is used, and free again after that.
// Rules: rules/memory/borrowing.md — §§ 8.1(9), 12(7); rules/memory/lifetime_analysis.md — § 11.
func TestMatchValueReferenceEndsAtLastUse(t *testing.T) {
	const head = `module main
fn Find(value: ref int, yes: bool) Option[ref int] { if yes { return Some(value) }
    return None }
fn X(yes: bool) void {
    let mut n := 1
    let k := 2
    let chosen := match Find(ref n, yes) { Some(found) => found
        None => ref k }
`
	const use, write = "    discard *chosen\n", "    n = 3\n"
	if _, errors := analyzeSourceWithAnalyzerRaw(t, head+use+write+"    discard n }\n"); len(errors) != 0 {
		t.Fatalf("write after the last use: %v", errors)
	}
	if _, errors := analyzeSourceWithAnalyzerRaw(t, head+write+use+"    discard n }\n"); len(errors) != 1 || errors[0].ID != "S1162" {
		t.Fatalf("write before the last use: %v", errors)
	}
}

// TestInvalidIterableKeepsItsBindings reports only the iterable: the bindings
// of the loop exist, whatever their type would have been.
// Rules: rules/control-flow/flowcontrol_for.md — § 12.
func TestInvalidIterableKeepsItsBindings(t *testing.T) {
	_, errors := analyzeSourceWithAnalyzerRaw(t, "module main\nfn X() void {\n    for item in Missing() { discard item }\n}\n")
	if len(errors) != 1 || errors[0].ID != "S1157" {
		t.Fatalf("errors = %v, want one S1157", errors)
	}
}
