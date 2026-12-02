package sema

import (
	"strings"
	"testing"
)

const ownerTransferPrelude = `module main

type Node struct {
    value: int,
}

impl Node {
    free {
    }
}

`

// Owner[T].Commit consumes a prepared reservation and an initialized T and
// returns exactly Owner[T]; Owner[T].Take consumes an Owner and returns its T
// with its destruction obligation. Both are static ordinary calls with
// call-entry consumption (OC-T08 commit part, OC-T10 transfer part, Take).
//
// Rules:
//   - rules/memory/owner.md — §§5(3)–(4), 6(1), 6(6), 9(1)–(2)
func TestOwnerCommitAndTake(t *testing.T) {
	valid := ownerTransferPrelude + `fn Commit(-> prepared: PreparedOwner[Node], -> node: Node) Owner[Node] {
    return Owner[Node].Commit(<-prepared, <-node)
}

fn Take(-> owner: Owner[Node]) Node {
    return Owner[Node].Take(<-owner)
}

fn RoundTrip(-> prepared: PreparedOwner[Node], -> node: Node) int {
    let owner := Owner[Node].Commit(<-prepared, <-node)
    let back := Owner[Node].Take(<-owner)
    return back.value
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("valid Commit/Take rejected: %v", errors)
	}
}

// The ordinary transfer rules reject a consumed owner, reusable sources
// without `<-`, Take while a returned reference is live, a payload of the
// wrong type and a PreparedOwner passed to Take; Commit is infallible, so try
// over it is rejected rather than inventing a failure channel (OC-T09,
// OC-T10 rejection part, OC-T11 Take conflicts).
//
// Rules:
//   - rules/memory/owner.md — §§5(4), 6(1)–(2), 6(6)
func TestOwnerCommitAndTakeRejections(t *testing.T) {
	for name, check := range map[string]struct{ body, want string }{
		"use after Take":        {"fn F(-> owner: Owner[Node]) int {\n    let node := Owner[Node].Take(<-owner)\n    discard node\n    let again := owner.Borrow()\n    return again.value\n}\n", "no longer available"},
		"missing move marker":   {"fn F(-> prepared: PreparedOwner[Node], -> node: Node) Owner[Node] {\n    return Owner[Node].Commit(prepared, node)\n}\n", "must use explicit <- ownership transfer"},
		"Take while borrowed":   {"fn F(-> owner: Owner[Node]) int {\n    let r := owner.Borrow()\n    let node := Owner[Node].Take(<-owner)\n    discard node\n    return r.value\n}\n", "cannot move owner while it is borrowed"},
		"wrong payload":         {"fn F(-> prepared: PreparedOwner[Node], value: int) Owner[Node] {\n    return Owner[Node].Commit(<-prepared, value)\n}\n", "argument 2 to Owner.Commit must be Node, got int"},
		"Take prepared":         {"fn F(-> prepared: PreparedOwner[Node]) Node {\n    return Owner[Node].Take(<-prepared)\n}\n", "argument 1 to Owner.Take must be Owner[Node], got PreparedOwner[Node]"},
		"try infallible Commit": {"fn F(-> prepared: PreparedOwner[Node], -> node: Node) Result[Owner[Node], AllocationError] {\n    let owner := try Owner[Node].Commit(<-prepared, <-node)\n    return Ok(<-owner)\n}\n", "try requires Result expression"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, ownerTransferPrelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}
