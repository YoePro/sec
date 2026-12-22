package sema

import (
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const arenaArgumentHelpers = `module main

type Counter struct {
    value: int
}

impl Counter {
    fn Clear(arena: ref mut Arena) void {
        arena.Reset()
    }

    fn Keep(arena: ref mut Arena) void {
        discard arena
    }
}

type Pair struct {
    left: ref mut int
}

fn Both(cell: ref mut int, arena: ref mut Arena) void {
    arena.Reset()
    *cell = 3
}

fn Through(cell: ref mut int, arena: ref mut Arena) void {
    Both(cell, arena)
}

fn First(arena: ref mut Arena, cell: ref int) void {
    arena.Reset()
    discard *cell
}

fn Grow(cell: ref mut int, arena: ref mut Arena) Result[void, AllocationError] {
    discard try arena.New[int]()
    *cell = 3
    return Ok()
}

fn Holding(-> pair: Pair, arena: ref mut Arena) void {
    arena.Reset()
    *pair.left = 3
}

fn Value(count: int, arena: ref mut Arena) void {
    arena.Reset()
    discard count
}

`

// TestArgumentIntoResetArena rejects a call that passes an Arena the callee
// may Reset together with a reference into it, and accepts one whose callee
// only allocates, that passes a copied value or that concerns another Arena.
// Rules: rules/memory/reference_model.md — § 45(6); rules/memory/arena.md — §§ 36, 44.
func TestArgumentIntoResetArena(t *testing.T) {
	for name, test := range map[string]struct {
		body string
		want string
	}{
		"direct":             {"    Both(cell, ref mut mem)", "cannot pass arena mem to Both, which may Reset it, together with cell"},
		"implicit reference": {"    Both(cell, mem)", "together with cell"},
		"transitive":         {"    Through(cell, ref mut mem)", "cannot pass arena mem to Through"},
		"arena first":        {"    First(ref mut mem, cell)", "together with cell"},
		"reborrowed":         {"    Both(ref mut *cell, ref mut mem)", "refers to storage of that arena"},
		"receiver":           {"    counter.Clear(ref mut mem)", "together with counter"},
		"alias":              {"    let alias := ref mut mem\n    Both(cell, alias)", "cannot pass arena mem to Both"},
		"holder":             {"    Holding(Pair { left: <- cell }, ref mut mem)", "refers to storage of that arena"},
		"named holder":       {"    let pair := Pair { left: <- cell }\n    Holding(<- pair, ref mut mem)", "together with pair"},
		"allocates":          {"    try Grow(cell, ref mut mem)", ""},
		"receiver allocates": {"    counter.Keep(ref mut mem)", ""},
		"copied value":       {"    Value(*cell, ref mut mem)", ""},
		"other arena":        {"    let mut other: Arena := Arena {}\n    Both(cell, ref mut other)", ""},
		"ordinary place":     {"    let mut local := 1\n    Both(ref mut local, ref mut mem)", ""},
	} {
		t.Run(name, func(t *testing.T) {
			source := arenaArgumentHelpers + "fn Use() Result[void, AllocationError] {\n    let mut mem: Arena := Arena {}\n    let cell := try mem.New[int]()\n    let counter := try mem.New[Counter]()\n    discard *cell\n    discard counter.value\n" + test.body + "\n    return Ok()\n}\n"
			errors := analyzeSourceRaw(t, source)
			if test.want == "" {
				assertSemaErrors(t, errors, nil)
				return
			}
			if len(errors) != 1 || errors[0].ID != diagnostics.ArenaResetLiveDependency || !strings.Contains(errors[0].Message, test.want) || errors[0].Help == "" || len(errors[0].Related) == 0 {
				t.Fatalf("errors = %+v", errors)
			}
		})
	}
}

// TestStaleHeldArenaReference rejects reading a reference stored in a field or
// element after its Arena was reset, directly or by a callee, and accepts a
// replaced reference and the other fields of the holder.
// Rules: rules/memory/arena.md — §§ 38(1–4), 44(1).
func TestStaleHeldArenaReference(t *testing.T) {
	const holder = "    let mut pair := Tagged { left: <- cell, count: 1 }\n"
	for name, test := range map[string]struct {
		body string
		want string
	}{
		"field":          {holder + "    mem.Reset()\n    *pair.left = 3", "cannot use pair.left after arena mem was reset"},
		"read":           {holder + "    mem.Reset()\n    discard *pair.left", "cannot use pair.left after arena mem was reset"},
		"callee":         {holder + "    Clear(ref mut mem)\n    *pair.left = 3", "cannot use pair.left after arena mem was reset"},
		"nested":         {holder + "    let outer := Outer { inner: <- pair }\n    mem.Reset()\n    *outer.inner.left = 3", "cannot use outer.inner.left after arena mem was reset"},
		"one branch":     {holder + "    if flag {\n        mem.Reset()\n    }\n    *pair.left = 3", "cannot use pair.left after arena mem was reset"},
		"loop":           {holder + "    while flag {\n        *pair.left = 3\n        mem.Reset()\n    }", "cannot use pair.left after arena mem was reset"},
		"before":         {holder + "    *pair.left = 3\n    mem.Reset()", ""},
		"other field":    {holder + "    mem.Reset()\n    discard pair.count", ""},
		"replaced":       {holder + "    mem.Reset()\n    let fresh := try mem.New[int]()\n    pair.left <- fresh\n    *pair.left = 3", ""},
		"replaced whole": {holder + "    mem.Reset()\n    let fresh := try mem.New[int]()\n    pair = Tagged { left: <- fresh, count: 2 }\n    *pair.left = 3", ""},
		"other arena":    {holder + "    let mut other: Arena := Arena {}\n    other.Reset()\n    *pair.left = 3", ""},
	} {
		t.Run(name, func(t *testing.T) {
			source := "module main\n\ntype Tagged struct {\n    left: ref mut int,\n    count: int\n}\n\ntype Outer struct {\n    inner: Tagged\n}\n\nfn Clear(arena: ref mut Arena) void {\n    arena.Reset()\n}\n\nfn Use(flag: bool) Result[void, AllocationError] {\n    if flag {\n        return Ok()\n    }\n    let mut mem: Arena := Arena {}\n    let cell := try mem.New[int]()\n" + test.body + "\n    return Ok()\n}\n"
			errors := analyzeSourceRaw(t, source)
			if test.want == "" {
				assertSemaErrors(t, errors, nil)
				return
			}
			if len(errors) != 1 || errors[0].ID != diagnostics.ArenaUseAfterInvalidation || !strings.Contains(errors[0].Message, test.want) {
				t.Fatalf("errors = %+v", errors)
			}
		})
	}
}

// TestUnknownCalleeMayResetArena treats a callee without an analyzed body as
// one that may Reset the mutable Arena it receives, and uses the summary of a
// function value that is known to hold one named function.
// Rules: rules/memory/arena.md — §§ 44(1–2), 132(7).
func TestUnknownCalleeMayResetArena(t *testing.T) {
	const declarations = "module main\n\ninterface Clearer {\n    fn Clear(arena: ref mut Arena) void\n    fn Look(arena: ref Arena) void\n}\n\nfn Clear(arena: ref mut Arena) void {\n    arena.Reset()\n}\n\nfn Grow(arena: ref mut Arena) void {\n    discard arena.HasResetHeadroom\n}\n\n"
	const allocate = "    let mut mem: Arena := Arena {}\n    let cell := try mem.New[int]()\n"
	for name, test := range map[string]struct {
		signature, body string
		stale           bool
	}{
		"function value":        {"operation: fn(ref mut Arena) void", "    operation(ref mut mem)", true},
		"shared function value": {"operation: fn(ref Arena) void", "    operation(ref mem)", false},
		"interface":             {"target: ref Clearer", "    target.Clear(ref mut mem)", true},
		"interface shared":      {"target: ref Clearer", "    target.Look(ref mem)", false},
		"known resetting":       {"", "    let operation := Clear\n    operation(ref mut mem)", true},
		"known preserving":      {"", "    let operation := Grow\n    operation(ref mut mem)", false},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, declarations+"fn Use("+test.signature+") Result[void, AllocationError] {\n"+allocate+test.body+"\n    *cell = 3\n    return Ok()\n}\n")
			if !test.stale {
				assertSemaErrors(t, errors, nil)
				return
			}
			if len(errors) != 1 || errors[0].ID != diagnostics.ArenaUseAfterInvalidation {
				t.Fatalf("errors = %+v", errors)
			}
		})
	}
	errors := analyzeSourceRaw(t, declarations+"fn Use(operation: fn(ref mut int, ref mut Arena) void) Result[void, AllocationError] {\n"+allocate+"    operation(cell, ref mut mem)\n    return Ok()\n}\n")
	if len(errors) != 1 || errors[0].ID != diagnostics.ArenaResetLiveDependency || !strings.Contains(errors[0].Message, "cannot pass arena mem to operation, which may Reset it, together with cell") {
		t.Fatalf("errors = %+v", errors)
	}
}

// TestArenaResetThroughStoredReference keeps the summary of a function that
// resets its Arena parameter through a stored, renamed or captured reference,
// and leaves an Arena the function owns out of it.
// Rules: rules/memory/arena.md — §§ 4.2, 44, 68(3)–(4).
func TestArenaResetThroughStoredReference(t *testing.T) {
	const declarations = "module main\n\ntype Holder struct {\n    arena: ref mut Arena\n}\n\nfn Clear(arena: ref mut Arena) void {\n    arena.Reset()\n}\n\n"
	for name, test := range map[string]struct {
		body string
		want []int
	}{
		"stored":    {"    let mut held := Holder { arena: <- arena }\n    Clear(held.arena)", []int{0}},
		"read back": {"    let held := Holder { arena: <- arena }\n    let again :<- held.arena\n    again.Reset()", []int{0}},
		"renamed":   {"    let again :<- arena\n    again.Reset()", []int{0}},
		"own arena": {"    let mut own: Arena := Arena {}\n    own.Reset()\n    Clear(ref mut own)\n    discard arena.HasResetHeadroom", nil},
		"own alias": {"    let mut own: Arena := Arena {}\n    let alias := ref mut own\n    alias.Reset()\n    discard arena.HasResetHeadroom", nil},
	} {
		analyzer, errors := analyzeSourceWithAnalyzerRaw(t, declarations+"fn Use(arena: ref mut Arena) void {\n"+test.body+"\n}\n")
		if len(errors) != 0 {
			t.Errorf("%s: %v", name, errors)
		}
		if got := analyzer.functions["Use"][0].ArenaParameterResets; !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: resets = %v, want %v", name, got, test.want)
		}
	}
}
