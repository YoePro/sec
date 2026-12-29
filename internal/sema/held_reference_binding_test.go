package sema

import (
	"strings"
	"testing"
)

// A binding that reads a reference out of a parameter keeps the caller-owned
// origin of what the field refers to. Storage of the call itself still never
// leaves it.
//
// Rules: rules/memory/lifetime_analysis.md — §§ 8.1, 28; rules/memory/borrowing.md — §§ 12-14.
func TestBindingOfAParametersStoredReferenceKeepsTheCallersOrigin(t *testing.T) {
	const types = `module main
type View struct { items: ref int[], count: int }
type Cells struct { cells: ref mut int[] }
type Outer struct { inner: Cells, tag: int }
type Label struct { text: StringView }
type Owned struct { values: int[4] }
`
	for name, body := range map[string]string{
		"field":            "fn F(v: View) ref int[] {\n let x := v.items\n return x\n}",
		"typed binding":    "fn F(v: View) ref int[] {\n let x: ref int[] := v.items\n return ref x[1..<2]\n}",
		"array element":    "fn F(v: View[2]) ref int[] {\n let x := v[1].items\n return x\n}",
		"moved mutable":    "fn F(->c: Cells) ref mut int[] {\n let x :<- c.cells\n return <-x\n}",
		"nested mutable":   "fn F(->o: Outer) ref mut int[] {\n let x :<- o.inner.cells\n return <-x\n}",
		"view":             "fn F(l: Label) StringView {\n let x := l.text\n return x\n}",
		"copied aggregate": "fn F(v: View) ref int[] {\n let w := v\n let x := w.items\n return x\n}",
	} {
		t.Run(name, func(t *testing.T) {
			if errors := analyzeSource(t, types+body+"\nfn main() int { return 0 }\n"); len(errors) != 0 {
				t.Fatalf("unexpected diagnostics: %v", errors)
			}
		})
	}
	for name, body := range map[string]string{
		"field of the parameter": "fn F(v: View) ref int {\n let x := ref v.count\n return x\n}",
		"array of the parameter": "fn F(o: Owned) ref int[] {\n let x := ref o.values[..]\n return x\n}",
		"field given a local":    "fn F(v: View) ref int[] {\n let mut w := v\n let a := [1, 2]\n w.items = ref a[..]\n let x := w.items\n return x\n}",
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSource(t, types+body+"\nfn main() int { return 0 }\n")
			if len(errors) != 1 || !strings.Contains(errors[0].Error(), "S1128") && string(errors[0].ID) != "S1128" {
				t.Fatalf("diagnostics = %v, want S1128 alone", errors)
			}
		})
	}
	errors := analyzeSource(t, types+"fn F(->c: Cells) void {\n let x :<- c.cells\n let y :<- c.cells\n}\nfn main() int { return 0 }\n")
	if len(errors) == 0 {
		t.Fatal("a field moved twice was accepted")
	}
}
