package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const arenaReturnHelpers = `module main

fn Make(arena: ref mut Arena) Result[ref mut int, AllocationError] {
    return arena.New[int]()
}

fn Filled(arena: ref mut Arena) Result[ref mut int, AllocationError] {
    let cell := try arena.New[int]()
    *cell = 7
    return Ok(cell)
}

fn Through(arena: ref mut Arena) Result[ref mut int, AllocationError] {
    return Make(arena)
}

fn Fresh(arena: ref mut Arena) Result[ref mut int, AllocationError] {
    arena.Reset()
    return arena.New[int]()
}

fn Either(first: bool, left: ref mut Arena, right: ref mut Arena) Result[ref mut int, AllocationError] {
    if first {
        return left.New[int]()
    }
    return right.New[int]()
}

fn Same(cell: ref mut int) ref mut int {
    return cell
}

fn Kept(cell: ref mut int) Result[ref mut int, AllocationError] {
    return Ok(cell)
}

`

// TestReturnedArenaReferenceKeepsItsEpoch follows a reference into a lent
// Arena out of the function that allocated it: a later Reset makes it stale
// and it cannot leave the function that owns the Arena.
// Rules: rules/memory/arena.md — §§ 38(1–4), 44(1); rules/memory/lifetime_analysis.md — § 28.
func TestReturnedArenaReferenceKeepsItsEpoch(t *testing.T) {
	const stale = "after arena mem was reset"
	for name, test := range map[string]struct{ body, want string }{
		"allocation":        {"    let cell := try Make(ref mut mem)\n    mem.Reset()\n    *cell = 1", stale},
		"wrapped":           {"    let cell := try Filled(ref mut mem)\n    mem.Reset()\n    *cell = 1", stale},
		"through a caller":  {"    let cell := try Through(ref mut mem)\n    mem.Reset()\n    *cell = 1", stale},
		"through an alias":  {"    let alias := ref mut mem\n    let cell := try Make(alias)\n    alias.Reset()\n    *cell = 1", stale},
		"either arena":      {"    let cell := try Either(flag, ref mut other, ref mut mem)\n    mem.Reset()\n    *cell = 1", stale},
		"argument in Ok":    {"    let cell := try mem.New[int]()\n    let same := try Kept(cell)\n    mem.Reset()\n    *same = 1", stale},
		"stale at the call": {"    let cell := try Make(ref mut mem)\n    let next := try Fresh(ref mut mem)\n    *next = 1\n    *cell = 1", stale},
		"reset in callee":   {"    let next := try Fresh(ref mut mem)\n    *next = 1", ""},
		"used before":       {"    let cell := try Make(ref mut mem)\n    *cell = 1\n    mem.Reset()", ""},
		"other arena":       {"    let cell := try Make(ref mut mem)\n    other.Reset()\n    *cell = 1", ""},
		"ordinary storage":  {"    let mut local := 1\n    let same := try Kept(ref mut local)\n    mem.Reset()\n    *same = 1", ""},
	} {
		errors := analyzeSourceRaw(t, arenaReturnHelpers+"fn Use(flag: bool) Result[void, AllocationError] {\n    let mut mem: Arena := Arena {}\n    let mut other: Arena := Arena {}\n    if flag {\n        discard try other.New[int]()\n        mem.Reset()\n    }\n"+test.body+"\n    return Ok()\n}\n")
		if test.want == "" {
			if len(errors) != 0 {
				t.Errorf("%s: %v", name, errors)
			}
			continue
		}
		if len(errors) != 1 || errors[0].ID != diagnostics.ArenaUseAfterInvalidation || !strings.Contains(errors[0].Message, test.want) {
			t.Errorf("%s: errors = %+v", name, errors)
		}
	}
	for name, body := range map[string]string{
		"held":     "    let cell := try Make(ref mut mem)\n    return Ok(cell)",
		"direct":   "    return Make(ref mut mem)",
		"own New":  "    return mem.New[int]()",
		"argument": "    let cell := try mem.New[int]()\n    return Kept(cell)",
	} {
		errors := analyzeSourceRaw(t, arenaReturnHelpers+"fn Escape() Result[ref mut int, AllocationError] {\n    let mut mem: Arena := Arena {}\n"+body+"\n}\n")
		if len(errors) != 1 || errors[0].ID != diagnostics.EscapeLocalStorage {
			t.Errorf("%s: errors = %+v", name, errors)
		}
	}
}
