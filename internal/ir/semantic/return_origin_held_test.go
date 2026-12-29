package semantic

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const heldSliceSource = `module main
type View struct {
    items: ref int[],
}
fn Items(view: ref View) ref int[] { return view.items }
fn Tail(view: ref View) ref int[] { return ref view.items[1..<3] }
fn Take(view: View) ref int[] { return view.items }
fn Local(values: ref int[]) ref int[] {
    let view := View { items: values }
    return view.items
}
fn Through(values: ref int[]) ref int[] {
    let view := View { items: values }
    return Tail(ref view)
}
fn main() int { return 0 }
`

// TestReturnedHeldReferencesNameWhatTheyReferTo checks that a returned slice
// read out of a struct has the dereference step in its origin, and that a local
// struct is no origin.
// Rules: rules/compiler/semantic_ir.md — § 45(12b).
func TestReturnedHeldReferencesNameWhatTheyReferTo(t *testing.T) {
	module, err := analyzedModule(t, heldSliceSource, 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"Items": "param#0.field#0.deref", "Tail": "param#0.field#0.deref[1..<3]", "Take": "param#0.field#0.deref",
		"Local": "param#0", "Through": "param#0[1..<3]",
	} {
		index := slices.IndexFunc(module.Functions, func(fn *Function) bool { return fn.Name == name })
		if index < 0 {
			t.Fatalf("no function %s", name)
		}
		if got := formatReturnOrigins(module.Functions[index].ReturnOrigins); got != " returns-from=["+want+"]" {
			t.Errorf("%s:%s, want %s", name, got, want)
		}
	}
	// The trace, not the summary, decides: an origin without the step is not
	// what the function returns.
	items := module.Functions[slices.IndexFunc(module.Functions, func(fn *Function) bool { return fn.Name == "Items" })]
	items.ReturnOrigins[0].Path = items.ReturnOrigins[0].Path[:1]
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "param#0.field#0.deref, which the origin summary does not list") {
		t.Errorf("a summary without the dereference step: %v", err)
	}
}

// TestReturnedReferenceFromMutableHolderIsNamed checks the boundary of a slice
// read back from a mutable local struct.
// Rules: rules/compiler/semantic_ir.md — § 45(12b).
func TestReturnedReferenceFromMutableHolderIsNamed(t *testing.T) {
	_, err := analyzedModule(t, `module main
type View struct {
    items: ref int[],
}
fn Last(a: ref int[], b: ref int[]) ref int[] {
    let mut view := View { items: a }
    view.items = b
    return view.items
}
fn main() int { return 0 }
`, 19)
	var unsupported *UnsupportedFeatureError
	if !errors.As(err, &unsupported) || unsupported.Feature != "returned reference read back from local storage" {
		t.Fatalf("got %v", err)
	}
}

// TestReferenceToStringViewIsNamed checks the boundary of `ref text[..]`, a
// reference to the view and not the view itself.
// Rules: rules/types/strings.md — "StringView".
func TestReferenceToStringViewIsNamed(t *testing.T) {
	_, err := analyzedModule(t, `module main
fn main() int {
    let word := "held"
    let text := ref word[..]
    discard text
    return 0
}
`, 19)
	var unsupported *UnsupportedFeatureError
	if !errors.As(err, &unsupported) || unsupported.Feature != "reference to a StringView value" {
		t.Fatalf("got %v", err)
	}
}

// TestMutableSliceMovesOutOfAnAggregateValue checks that only a field of an
// aggregate value gives up its mutable slice, and that a bound view or slice
// keeps the origin of the field it was read from.
// Rules: rules/compiler/semantic_ir.md — § 45(12b, 12c).
func TestMutableSliceMovesOutOfAnAggregateValue(t *testing.T) {
	const source = `module main
type Cells struct { cells: ref mut int[] }
type Outer struct { inner: Cells, tag: int }
type Label struct { text: StringView }
fn Direct(->c: Cells) ref mut int[] { return c.cells }
fn Bound(->o: Outer) ref mut int[] {
    let x :<- o.inner.cells
    return <-x
}
fn Name(l: Label) StringView {
    let text := l.text
    return text
}
fn main() int { return 0 }
`
	module, err := analyzedModule(t, source, 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"Direct": "param#0.field#0.deref", "Bound": "param#0.field#0.field#0.deref", "Name": "param#0.field#0.deref",
	} {
		index := slices.IndexFunc(module.Functions, func(fn *Function) bool { return fn.Name == name })
		if got := formatReturnOrigins(module.Functions[index].ReturnOrigins); got != " returns-from=["+want+"]" {
			t.Errorf("%s:%s, want %s", name, got, want)
		}
	}
	// A holder read from the whole value root is not a field of an aggregate.
	direct := module.Functions[slices.IndexFunc(module.Functions, func(fn *Function) bool { return fn.Name == "Direct" })]
	operations := direct.Blocks[0].Operations
	for index := range operations {
		if operations[index].Kind == OpPlaceValueRoot {
			operations[index].Kind = OpPlaceStorageRoot
		}
	}
	if err := verifyHolderReads(module.Types, direct); err == nil || !strings.Contains(err.Error(), "escapes through slice.move-mut") {
		t.Errorf("a move out of storage: %v", err)
	}
	// Moves out of mutable storage are a named boundary, never an internal error.
	_, err = analyzedModule(t, `module main
type Cells struct { cells: ref mut int[] }
fn F(->c: Cells) ref mut int[] {
    let mut held :<- c
    return held.cells
}
fn main() int { return 0 }
`, 19)
	var unsupported *UnsupportedFeatureError
	if !errors.As(err, &unsupported) {
		t.Errorf("a move out of a mutable binding: %v, want a named boundary", err)
	}
}

// TestViewOfAnOwnedFieldIsNotAHeldReference checks that a view of a whole
// owning array or string in a struct has the field as its origin: the struct
// stores the sequence itself, not a reference to it.
// Rules: rules/compiler/semantic_ir.md — § 45(12a, 12b).
func TestViewOfAnOwnedFieldIsNotAHeldReference(t *testing.T) {
	module, err := analyzedModule(t, `module main
type Box struct { Items: int[], Name: string }
fn Items(b: ref mut Box) ref mut int[] { return ref mut b.Items[..] }
fn Name(b: ref Box) StringView { return b.Name[..] }
fn main() int { return 0 }
`, 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"Items": "param#0.field#0", "Name": "param#0.field#1"} {
		index := slices.IndexFunc(module.Functions, func(fn *Function) bool { return fn.Name == name })
		if got := formatReturnOrigins(module.Functions[index].ReturnOrigins); got != " returns-from=["+want+"]" {
			t.Errorf("%s:%s, want %s", name, got, want)
		}
	}
}
