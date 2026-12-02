package main

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Owner tooling: hover on an Arena producer shows its exact result, the
// selected initializer and failure channel, receiver authority and storage
// dependency or domain proof; hover on Owner members shows their substituted
// signature and access contract; `arena.` completes the Owner integration
// members; and Owner rule violations reach the editor with their registered
// identities (missing domain proof, invalid payload).
//
// Rules:
//   - rules/memory/owner.md — §§5, 6(2), 6(6), 6(9), 9, 10(3)
//   - rules/tooling/lsp.md — "Hover", "Completion"
func TestOwnerTooling(t *testing.T) {
	text := `module main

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

fn F(arena: ref mut Arena, -> spare: Node) Result[int, AllocationError] {
    let owner := try arena.NewOwner[Node](1)
    let r := owner.Borrow()
    let x := r.value
    let unused := try arena.PrepareOwner[Node]()
    arena.AbandonPrepared(<-unused)
    let prepared := try arena.PrepareOwner[Node]()
    let other := Owner[Node].Commit(<-prepared, <-spare)
    discard other
    let back := Owner[Node].Take(<-owner)
    return Ok(x + back.value)
}

fn G(arena: ref mut Arena) Result[int, OwnerCreationError[ParseError]] {
    let owner := try arena.NewOwner[Checked](2)
    let value := Owner[Checked].Take(<-owner)
    return Ok(value.value)
}
`
	hoverAt := func(marker string, offsetInMarker int) string {
		index := strings.Index(text, marker)
		if index < 0 {
			t.Fatalf("marker %q not found", marker)
		}
		line := strings.Count(text[:index], "\n")
		character := index - strings.LastIndex(text[:index], "\n") - 1 + offsetInMarker
		result, ok := hoverForSource("file:///owner_tooling.sec", text, position{Line: line, Character: character})
		if !ok {
			t.Fatalf("no hover at %q", marker)
		}
		return result.Contents.Value
	}
	for _, check := range []struct {
		marker string
		offset int
		want   []string
	}{
		{"arena.NewOwner[Node]", 7, []string{"fn NewOwner[Node](...) Result[Owner[Node], AllocationError]", "Selected initializer: `init(value: int)`", "the selected initialization is infallible", "exclusive mutable borrow of `arena` for the whole invocation", "Reset or Release is rejected while it is live"}},
		{"arena.NewOwner[Checked]", 7, []string{"Result[Owner[Checked], OwnerCreationError[ParseError]]", "`Initialization(ParseError)` when the initializer fails"}},
		{"owner.Borrow", 7, []string{"fn Borrow() ref Node", "shared receiver borrow"}},
		{"arena.PrepareOwner", 7, []string{"fn PrepareOwner[Node]() Result[PreparedOwner[Node], AllocationError]", "the token holds no controller loan"}},
		{"arena.AbandonPrepared", 7, []string{"fn AbandonPrepared[Node](-> prepared: PreparedOwner[Node]) void", "Domain proof"}},
		{"Owner[Node].Commit", 13, []string{"static fn Commit(-> prepared: PreparedOwner[Node], -> value: Node) Owner[Node]"}},
		{"Owner[Node].Take", 13, []string{"static fn Take(-> owner: Owner[Node]) Node"}},
	} {
		contents := hoverAt(check.marker, check.offset)
		for _, want := range check.want {
			if !strings.Contains(contents, want) {
				t.Errorf("hover at %q is missing %q:\n%s", check.marker, want, contents)
			}
		}
	}

	completion := strings.Replace(text, "    let unused := try arena.PrepareOwner[Node]()\n", "    let unused := arena.\n", 1)
	offset := strings.Index(completion, "arena.\n") + len("arena.")
	labels := "," + completionLabels(completeSource("file:///owner_completion.sec", completion, offset)) + ","
	for _, want := range []string{"NewOwner", "PrepareOwner", "AbandonPrepared"} {
		if !strings.Contains(labels, ","+want+",") {
			t.Errorf("arena completion is missing %s: %s", want, labels)
		}
	}

	for source, id := range map[string]string{
		"module main\n\ntype Node struct {\n    value: int,\n}\n\nfn F(arena: ref mut Arena, -> token: PreparedOwner[Node]) void {\n    arena.AbandonPrepared(<-token)\n}\n": diagnostics.PreparedOwnerDomainUnproved,
		"module main\n\nfn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let p := try arena.PrepareOwner[ref int]()\n    discard p\n    return Ok()\n}\n":     diagnostics.InvalidOwnerType,
	} {
		found := false
		for _, reported := range analyze("file:///owner_diagnostics.sec", source) {
			found = found || reported.Code == id
		}
		if !found {
			t.Errorf("diagnostic %s did not reach the editor for:\n%s", id, source)
		}
	}
}
