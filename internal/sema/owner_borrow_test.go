package sema

import (
	"strings"
	"testing"
)

const ownerBorrowPrelude = `module main

fn Sink(-> owner: Owner[int]) void {
    discard owner
}

`

// Owner.Borrow and Owner.BorrowMut return ordinary references whose origin
// is the owner: shared reads and exclusive writes through the owner are
// valid, the member calls add no panic, allocation or blocking effect, and a
// reference derived from a borrowed parameter may be returned to its caller
// (OC-T11 borrow part).
//
// Rules:
//   - rules/memory/owner.md — §§6(2), 9(1)–(2)
//   - rules/memory/borrowing.md — Amendment Owner
func TestOwnerBorrowMembers(t *testing.T) {
	valid := ownerBorrowPrelude + `@noPanic
@noAlloc
@noBlock
fn Read(owner: ref Owner[int]) int {
    let value := owner.Borrow()
    return *value
}

fn Write(owner: ref mut Owner[int]) void {
    let value := owner.BorrowMut()
    *value = 3
}

fn Forward(owner: ref Owner[int]) ref int {
    return owner.Borrow()
}

fn Sequential(owner: ref mut Owner[int]) int {
    let first := owner.BorrowMut()
    *first = 1
    let second := owner.Borrow()
    return *second
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("valid Owner borrows rejected: %v", errors)
	}
}

// The ordinary borrow rules reject BorrowMut through a shared receiver,
// mutation while a shared Borrow is live, moving the owner while a returned
// reference is live, borrowing a consumed owner, returning a reference to a
// local owner, and member access on PreparedOwner (OC-T11 conflict part).
//
// Rules:
//   - rules/memory/owner.md — §§6(1)–(2), 6(5), 9(2)
//   - rules/memory/borrowing.md — Amendment Owner
func TestOwnerBorrowRejections(t *testing.T) {
	for name, check := range map[string]struct{ body, want string }{
		"shared receiver":     {"fn F(owner: ref Owner[int]) void {\n    let value := owner.BorrowMut()\n    *value = 4\n}\n", "method BorrowMut requires mutable receiver"},
		"conflicting borrows": {"fn F(owner: ref mut Owner[int]) void {\n    let shared := owner.Borrow()\n    let exclusive := owner.BorrowMut()\n    *exclusive = 1\n    let x := *shared\n    discard x\n}\n", "while it is shared borrowed"},
		"move while borrowed": {"fn F(-> owner: Owner[int]) void {\n    let r := owner.Borrow()\n    Sink(<-owner)\n    let x := *r\n    discard x\n}\n", "cannot move owner while it is borrowed"},
		"borrow after move":   {"fn F(-> owner: Owner[int]) void {\n    Sink(<-owner)\n    let r := owner.Borrow()\n    discard r\n}\n", "no longer available"},
		"local escape":        {"fn F(-> owner: Owner[int]) ref int {\n    return owner.Borrow()\n}\n", "cannot return reference to local variable owner"},
		"prepared token":      {"fn F(token: ref PreparedOwner[int]) void {\n    discard token.Borrow()\n}\n", "token.Borrow"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, ownerBorrowPrelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}
