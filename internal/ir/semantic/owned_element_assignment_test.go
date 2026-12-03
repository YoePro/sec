package semantic

import (
	"strings"
	"testing"
)

const ownedReplacementPrelude = `module main

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

type Pair struct {
    left: Token,
}

fn Sink(-> t: Token) void {
    discard t
}

`

// Owned replacement in Semantic IR: an owned element of a local fixed array,
// an owning dynamic array or a slice, a whole local, a stored field and a
// referent reached through `ref mut` are replaced by `=` with a fresh value or
// by `<-` with a moved source. The destination Place (and its bounds check) is
// formed before the replacement is evaluated, a moved source is consumed by
// own.move and cleanup.cancel, and own.replace-place destroys the old value
// exactly once. A fallible element replacement consumes its source only on
// the success edge, so a handler can still use it, and on a propagated failure
// the source is cleaned by the error-propagation exit.
//
// Rules:
//   - rules/collections/collections.md — §§ 8.3–8.4
//   - rules/memory/destruction.md — §§ 4, 13
//   - rules/foundations/operators.md — "Assignment evaluation order"
//   - rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 13, 64
func TestOwnedElementReplacement(t *testing.T) {
	module, err := analyzedModule(t, ownedReplacementPrelude+`fn FixedFresh(index: int) void {
    let mut slots: Token[2] := [Token { id: 1 }, Token { id: 2 }]
    slots[index] = Token { id: 3 }
    discard slots
}

fn FixedMoved(index: int, resource: Token) void {
    let mut slots: Token[2] := [Token { id: 1 }, Token { id: 2 }]
    slots[index] <- resource
    discard slots
}

fn DynamicMoved(index: int, resource: Token) void {
    let mut d: Token[] := []
    d[index] <- resource
    discard d
}

fn SliceFresh(index: int, values: ref mut Token[]) void {
    values[index] = Token { id: 4 }
}

fn LocalMoved(resource: Token) void {
    let mut slot := Token { id: 1 }
    slot <- resource
    discard slot
}

fn FieldMoved(resource: Token) void {
    let mut p := Pair { left: Token { id: 1 } }
    p.left <- resource
    discard p
}

fn DerefMoved(r: ref mut Token, resource: Token) void {
    *r <- resource
}

fn DerefFresh(r: ref mut Token) void {
    *r = Token { id: 2 }
}

fn FallibleHandled(index: int, resource: Token) void {
    let mut slots: Token[2] := [Token { id: 1 }, Token { id: 2 }]
    try slots[index] <- resource {
        Err(IndexError.OutOfBounds) => {
            Sink(<-resource)
        }
    }
    discard slots
}

fn FalliblePropagated(index: int, values: ref mut Token[], resource: Token) Result[void, IndexError] {
    try values[index] <- resource
    return Ok()
}
`, 18)
	if err != nil {
		t.Fatalf("owned replacements did not lower: %v", err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v", err)
	}
	for _, fn := range module.Functions {
		if strings.HasPrefix(fn.Name, "@free") || fn.Name == "Sink" {
			continue
		}
		replaces, moves := 0, 0
		for _, block := range fn.Blocks {
			placeSeen := false
			for _, op := range block.Operations {
				switch op.Kind {
				case OpPlaceArrayElement, OpSliceElementPlace, OpDynamicArrayElementPlace, OpPlaceField, OpPlaceStorageRoot, OpReferenceDerefPlace:
					placeSeen = true
				case OpOwnMove:
					moves++
				case OpOwnReplacePlace:
					replaces++
					if !placeSeen {
						t.Fatalf("%s: replacement before its destination Place:\n%s", fn.Name, Format(module))
					}
				case OpPlaceWrite:
					t.Fatalf("%s: owned replacement lowered as place.write:\n%s", fn.Name, Format(module))
				}
			}
		}
		if replaces != 1 {
			t.Fatalf("%s: %d own.replace-place, want exactly one:\n%s", fn.Name, replaces, Format(module))
		}
		if strings.Contains(fn.Name, "Moved") && moves != 1 || fn.Name == "FallibleHandled" && moves != 2 {
			t.Fatalf("%s: %d own.move (the source is consumed once per path):\n%s", fn.Name, moves, Format(module))
		}
	}
	printed := Format(module)
	propagated := printed[strings.Index(printed, "FalliblePropagated("):]
	if !strings.Contains(propagated, "cleanup.run-function exit=error-propagation") {
		t.Fatalf("propagated failure does not clean the unconsumed source:\n%s", propagated)
	}
}

// The verifier rejects premature source consumption: moving the source of a
// guarded element replacement ahead of its bounds check would consume it on
// the failure edge too (MD124-48).
// Rules: rules/compiler/semantic_ir.md — § 126.17.
func TestOwnedElementReplacementVerifier(t *testing.T) {
	module, err := analyzedModule(t, ownedReplacementPrelude+`fn FixedMoved(index: int, resource: Token) void {
    let mut slots: Token[2] := [Token { id: 1 }, Token { id: 2 }]
    slots[index] <- resource
    discard slots
}
`, 17)
	if err != nil {
		t.Fatal(err)
	}
	hoisted := false
	for _, fn := range module.Functions {
		if fn.Name != "FixedMoved" {
			continue
		}
		var move Operation
		var moveBlock *Block
		for _, block := range fn.Blocks {
			for index, op := range block.Operations {
				if op.Kind == OpOwnMove {
					move, moveBlock = op, block
					block.Operations = append(block.Operations[:index:index], block.Operations[index+1:]...)
					break
				}
			}
		}
		if moveBlock == nil {
			t.Fatal("no own.move")
		}
		entry := fn.Blocks[0]
		last := len(entry.Operations) - 1
		entry.Operations = append(entry.Operations[:last:last], move, entry.Operations[last])
		hoisted = true
	}
	if !hoisted {
		t.Fatal("FixedMoved not found")
	}
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "consumes its source before the guarded element Place") {
		t.Fatalf("verify = %v, want premature consumption rejected", err)
	}
}

// Element writes through a `ref mut` array and through the method receiver
// lower for trivial and owned elements, ordinary and fallible: the element
// Place is projected from the dereferenced reference or receiver field and
// guarded, a fallible write takes the typed IndexError edge, and an owned
// element is replaced with own.replace-place.
//
// Rules:
//   - rules/collections/collections.md — §§ 8.3–8.4
//   - rules/compiler/semantic_ir.md — § 126.17
//   - rules/declarations/functions.md — § 22
func TestElementWritesThroughReferences(t *testing.T) {
	module, err := analyzedModule(t, ownedReplacementPrelude+`type Box struct {
    items: int[2],
    tokens: Token[2],
}

impl Box {
    fn Set(index: int) void {
        self.items[index] = 1
    }

    fn TrySet(index: int) Result[void, IndexError] {
        try self.items[index] = 1
        return Ok()
    }

    fn Replace(index: int, resource: Token) Result[void, IndexError] {
        try self.tokens[index] <- resource
        return Ok()
    }
}

fn RefTrivial(index: int, r: ref mut int[2]) Result[void, IndexError] {
    r[index] = 2
    try r[index] = 3
    return Ok()
}

fn RefOwned(index: int, r: ref mut Token[2], resource: Token) Result[void, IndexError] {
    try r[index] <- resource
    return Ok()
}
`, 17)
	if err != nil {
		t.Fatalf("element writes through references did not lower: %v", err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v", err)
	}
	for _, name := range []string{"Box.Set", "Box.TrySet", "Box.Replace", "RefTrivial", "RefOwned"} {
		printed := Format(module)
		if !strings.Contains(printed, name+"(") {
			t.Fatalf("%s was not lowered:\n%s", name, printed)
		}
	}
	printed := Format(module)
	if strings.Count(printed, "own.replace-place") < 2 || !strings.Contains(printed, "enum.constant") {
		t.Fatalf("owned replacements or typed failure edges are missing:\n%s", printed)
	}
}

// Element paths deeper than one index lower through the same path builder:
// nested fixed arrays and struct fields inside owned local storage, and
// nested arrays of a receiver field, ordinary and fallible, trivial and owned.
// Every index of the path is guarded before the replacement is evaluated.
//
// Rules:
//   - rules/collections/collections.md — §§ 8.3–8.4
//   - rules/compiler/semantic_ir.md — § 126.17
func TestElementPathWrites(t *testing.T) {
	module, err := analyzedModule(t, ownedReplacementPrelude+`type Holder struct {
    tokens: Token[2],
}

type Grid struct {
    cells: int[2][2],
}

impl Grid {
    fn Set(i: int, j: int) Result[void, IndexError] {
        self.cells[i][j] = 1
        try self.cells[i][j] = 2
        return Ok()
    }
}

fn NestedOwned(i: int, j: int, resource: Token) void {
    let mut grid: Token[2][2] := [[Token { id: 1 }, Token { id: 2 }], [Token { id: 3 }, Token { id: 4 }]]
    grid[i][j] <- resource
    discard grid
}

fn FieldArrayOwned(i: int, resource: Token) void {
    let mut b := Holder { tokens: [Token { id: 1 }, Token { id: 2 }] }
    b.tokens[i] <- resource
    discard b
}

fn TryNestedOwned(i: int, j: int, resource: Token) Result[void, IndexError] {
    let mut grid: Token[2][2] := [[Token { id: 1 }, Token { id: 2 }], [Token { id: 3 }, Token { id: 4 }]]
    try grid[i][j] <- resource
    discard grid
    return Ok()
}
`, 17)
	if err != nil {
		t.Fatalf("element paths did not lower: %v", err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v", err)
	}
	printed := Format(module)
	nested := printed[strings.Index(printed, "TryNestedOwned("):]
	if strings.Count(nested, "place.array-index-in-bounds") != 2 || strings.Count(nested, "enum.constant") != 2 || !strings.Contains(nested, "own.replace-place") {
		t.Fatalf("fallible nested owned path does not guard both indexes with the typed edge:\n%s", nested)
	}
}
