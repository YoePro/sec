package semantic

import (
	"strings"
	"testing"
)

const allocatingFreeSource = `module main

type Tag struct { n: int, }

impl Tag {
    free {
        let c := 'a'
        let text := "end" + c
        discard text
        let n := self.n
        discard n
    }
}

type Pair struct { left: Tag, }

let mut Kept := Tag{ n: 7 }

fn Ends() void {
    let pair := Pair{ left: Tag{ n: 1 } }
    let n := pair.left.n
    discard n
}

fn Drops() void { discard Tag{ n: 2 } }

fn Passes(tag: Tag) Tag { return tag }

fn main() int {
    Ends()
    Drops()
    return 0
}
`

// A free that allocates takes the hidden context, the functions that end such a
// value have one, and one that only passes the value on has none.
// Rules: rules/memory/destruction.md — § 15; rules/memory/allocation.md — § 6;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56–60.
func TestAllocatingFreeTakesTheAmbientContext(t *testing.T) {
	module, err := analyzedModuleWithOptions(t, allocatingFreeSource, BuildOptions{MaxPackage: 25, StaticTeardown: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("%v\n%s", err, Format(module))
	}
	if taking := destructionPlansTakingContext(module); !taking["destroy:main:struct:Pair"] || !taking["destroy:main:struct:Tag"] {
		t.Errorf("plans with a context: %v", taking)
	}
	var drops *Function
	for _, fn := range module.Functions {
		want := fn.Name == "Ends" || fn.Name == "Drops" || strings.Contains(string(fn.ID), "free")
		if fn.RequiresAllocationContext != want {
			t.Errorf("%s: requires a context = %v", fn.ID, fn.RequiresAllocationContext)
		}
		if fn.StaticTeardown && fn.Blocks[0].Operations[0].Kind != OpAllocationContextTarget {
			t.Errorf("static teardown has no context of its own:\n%s", Format(module))
		}
		if fn.Name == "Drops" {
			drops = fn
		}
	}
	// Without the context the value has nowhere to allocate when it ends.
	drops.Parameters, drops.RequiresAllocationContext = nil, false
	if err := verifyAllocationContexts(module, drops, map[FunctionID]*Function{}); err == nil || !strings.Contains(err.Error(), "whose free allocates") {
		t.Errorf("ending a value whose free allocates needs a context: %v", err)
	}
}
