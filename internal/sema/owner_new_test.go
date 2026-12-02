package sema

import (
	"strings"
	"testing"
)

const ownerNewPrelude = `module main

type ParseError enum error {
    Negative,
}

type Node struct {
    value: int,
}

impl Node {
    init(value: int) {
        self.value = value
    }
}

type Checked struct {
    value: int,
}

impl Checked {
    init(value: int) ParseError {
        if value < 0 {
            return Err(ParseError.Negative)
        }
        self.value = value
    }
}

type Ratio struct {
    value: int,
}

impl Ratio {
    init(divisor: int) {
        self.value = 100 / divisor
    }
}

type Plain struct {
    value: int,
}

`

// Arena.NewOwner[T](arguments) selects T's initialization first, exactly as
// `new T(arguments)`, then types the result: an infallible init or implicit
// default gives Result[Owner[T], AllocationError] and an init with error E
// gives Result[Owner[T], OwnerCreationError[E]]; the issued Owner depends on
// the receiver's ArenaDomain (OC-T01, OC-T03, OC-T14 result channels).
//
// Rules:
//   - rules/memory/owner.md — §§5(2), 5(10), 9(3)–(4)
func TestArenaNewOwner(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, ownerNewPrelude+`fn Direct(arena: ref mut Arena) Result[int, AllocationError] {
    let owner := try arena.NewOwner[Node](42)
    let node := Owner[Node].Take(<-owner)
    return Ok(node.value)
}

fn Fallible(arena: ref mut Arena) Result[int, OwnerCreationError[ParseError]] {
    let owner := try arena.NewOwner[Checked](7)
    let value := Owner[Checked].Take(<-owner)
    return Ok(value.value)
}

fn Handled(arena: ref mut Arena) int {
    let owner := try arena.NewOwner[Checked](-1) {
        Err(.Initialization(error)) => {
            discard error
            return 1
        }
        Err(.Allocation(error)) => {
            discard error
            return 2
        }
    }
    discard owner
    return 0
}

fn Implicit(arena: ref mut Arena) Result[void, AllocationError] {
    let owner := try arena.NewOwner[Plain]()
    discard owner
    return Ok()
}

fn main() int {
    return 0
}
`)
	if len(errors) != 0 {
		t.Fatalf("valid NewOwner rejected: %v", errors)
	}
	results := map[string]bool{}
	for call, production := range analyzer.resolvedOwnerProductions {
		if production.Kind != OwnerProductionNew {
			continue
		}
		if production.Construction == nil || production.Domain == "" {
			t.Errorf("%s production = %+v", call.String(), production)
		}
		results[typeDisplayName(analyzer.expressionTypes[call])] = true
	}
	for _, want := range []string{"Result[Owner[Node], AllocationError]", "Result[Owner[Checked], OwnerCreationError[ParseError]]", "Result[Owner[Plain], AllocationError]"} {
		if !results[want] {
			t.Errorf("missing NewOwner result %s in %v", want, results)
		}
	}
}

// NewOwner uses ordinary call and effect semantics: mismatched init
// arguments, a shared receiver, an unhandled initializer channel and a live
// Owner across Reset are rejected; the selected initializer's panic and the
// construction's allocation reach @noPanic and @noAlloc callers (OC-T02,
// OC-T04–OC-T07 Sema part).
//
// Rules:
//   - rules/memory/owner.md — §§5(7)–(9), 9(3)
func TestArenaNewOwnerRejections(t *testing.T) {
	for name, check := range map[string]struct{ body, want string }{
		"init arguments":      {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let owner := try arena.NewOwner[Node](\"x\")\n    discard owner\n    return Ok()\n}\n", "must be int, got string"},
		"shared receiver":     {"fn F(arena: ref Arena) Result[void, AllocationError] {\n    let owner := try arena.NewOwner[Node](1)\n    discard owner\n    return Ok()\n}\n", "Arena.NewOwner requires mutable arena arena"},
		"initializer channel": {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let owner := try arena.NewOwner[Checked](1)\n    discard owner\n    return Ok()\n}\n", "bodyless try propagates OwnerCreationError[ParseError]"},
		"reset while owned":   {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let owner := try arena.NewOwner[Node](1)\n    arena.Reset()\n    discard owner\n    return Ok()\n}\n", "while dependency owner remains live"},
		"initializer panic":   {"@noPanic\nfn F(arena: ref mut Arena) void {\n    let owner := arena.NewOwner[Ratio](0)\n    discard owner\n}\n", "does not satisfy @noPanic"},
		"allocation":          {"@noAlloc\nfn F(arena: ref mut Arena) void {\n    let owner := arena.NewOwner[Node](1)\n    discard owner\n}\n", "does not satisfy @noAlloc"},
		"reference payload":   {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let owner := try arena.NewOwner[ref int]()\n    discard owner\n    return Ok()\n}\n", "cannot own the immediate safe-reference type ref int"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, ownerNewPrelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}
