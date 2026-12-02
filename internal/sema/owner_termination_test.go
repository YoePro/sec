package sema

import (
	"strings"
	"testing"
)

const ownerTerminationPrelude = `module main

type Node struct {
    value: int,
}

type Guard struct {
    divisor: int,
}

impl Guard {
    free {
        let ratio := 100 / self.divisor
        discard ratio
    }
}

type Chain union {
    Link {
        value: int,
        next: Owner[Chain],
    },
    End
}

`

// Owner termination: ending an Owner destroys its payload exactly once
// through the payload's own plan, so its cleanup effects are exactly the
// payload's (none for a trivially destructible payload, Guard.free's panic
// for Guard); a recursive Owner graph has a finite plan; an unused
// PreparedOwner terminates without initializing or freeing a payload and
// with no effect; a generic payload stays unproven (OC-T11 discard and
// destruction, OC-T12 destruction part).
//
// Rules:
//   - rules/memory/owner.md — §§2(7), 6(3)–(4), 6(7)–(8), 6(12)
//   - rules/memory/destruction.md — §29(6)
func TestOwnerTermination(t *testing.T) {
	valid := ownerTerminationPrelude + `@noPanic
@noAlloc
@noBlock
fn DropOwner(-> owner: Owner[Node]) void {
    discard owner
}

@noPanic
@noAlloc
@noBlock
fn DropPrepared(-> prepared: PreparedOwner[Guard]) void {
    discard prepared
}

@noPanic
fn DropChain(-> chain: Owner[Chain]) void {
    discard chain
}

fn Sink(-> node: Node) void {
    discard node
}

@noPanic
fn ViaTake(-> owner: Owner[Node]) void {
    Sink(Owner[Node].Take(<-owner))
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("owner termination with effect-free payloads rejected: %v", errors)
	}

	for name, check := range map[string]struct{ body, want string }{
		"payload free panics": {"@noPanic\nfn F(-> owner: Owner[Guard]) void {\n    discard owner\n}\n", "via F -> Guard.free"},
		"generic payload":     {"@noPanic\nfn F[T](-> owner: Owner[T]) void {\n    discard owner\n}\n", "may-panic-unknown-callee"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, ownerTerminationPrelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}

// The destruction plans are explicit: Owner[T] is an owner plan whose element
// is T's plan (non-trivial even for a trivial T), PreparedOwner[T] is a
// prepared-owner plan with no payload step, and a recursive Owner graph
// resolves to a finite plan set.
//
// Rules:
//   - rules/memory/owner.md — §§2(7), 6(3)–(4), 6(7)
//   - rules/memory/destruction.md — §§29(1)–(6)
func TestOwnerDestructionPlans(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, ownerTerminationPrelude+"fn main() int {\n    return 0\n}\n")
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	owner := analyzer.intrinsicGenericType("Owner", analyzer.types["int"])
	plans := ResolveDestructionPlans(owner)
	root := plans.Plans[plans.Root]
	if root.Kind != DestructionOwner || root.Element == "" || plans.Plans[root.Element].Kind != DestructionTrivial {
		t.Fatalf("Owner[int] plan = %+v (%+v)", root, plans.Plans[root.Element])
	}
	prepared := ResolveDestructionPlans(analyzer.intrinsicGenericType("PreparedOwner", analyzer.types["Guard"]))
	if plan := prepared.Plans[prepared.Root]; plan.Kind != DestructionPreparedOwner || plan.Element != "" || len(prepared.Plans) != 1 {
		t.Fatalf("PreparedOwner[Guard] plans = %+v", prepared.Plans)
	}
	chain := ResolveDestructionPlans(analyzer.intrinsicGenericType("Owner", analyzer.types["Chain"]))
	if len(chain.Plans) == 0 || chain.Plans[chain.Root].Kind != DestructionOwner {
		t.Fatalf("recursive Owner[Chain] plans = %+v", chain.Plans)
	}
}
