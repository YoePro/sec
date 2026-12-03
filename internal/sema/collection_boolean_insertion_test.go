package sema

import (
	"strings"
	"testing"
)

// MD-135 boolean insertions: list.Insert(index, <-value) and set.Add(<-value)
// reserve a directly moved source and accept it only on Ok(true). The
// operation's own Err handler sees the source available; after the success
// edge it is conditionally available (Ok(false) - an invalid position or a
// duplicate - keeps it owned), so a plain use is rejected while an
// `is available` refinement may consume it; a named move-only source still
// needs `<-`, a wrong element type is rejected, and copyable or fresh values
// are unaffected (MD-135 T35-T42; collections.md §§ 6.7A(5)-(6), 13.10, 15.3).
//
// Rules:
//   - rules/collections/collections.md — §§ 6.7A(5)–(6), 13.10, 15.3
//   - rules/memory/ownership.md — §§ 20–21
func TestCollectionBooleanInsertionOwnership(t *testing.T) {
	valid := mapUpsertPrelude + `fn InsertHandled(values: ref mut list[Token], tok: Token) void {
    let inserted := try values.Insert(0, <-tok) {
        Err(_) => {
            Sink(<-tok)
            return
        }
    }
    if tok is available {
        Sink(<-tok)
    }
    discard inserted
}

fn AddRefined(values: ref mut set[Token], tok: Token) Result[bool, CollectionError] {
    let added := try values.Add(<-tok)
    if tok is available {
        Sink(<-tok)
    }
    return Ok(added)
}

fn Copyable(values: ref mut list[int], numbers: ref mut set[int], value: int) Result[bool, CollectionError] {
    let inserted := try values.Insert(0, value)
    let added := try numbers.Add(value)
    return Ok(inserted && added && value > 0)
}

fn Fresh(values: ref mut set[Token]) Result[bool, CollectionError] {
    return Ok(try values.Add(Token { id: 3 }))
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("valid boolean insertions rejected: %v", errors)
	}
	for name, check := range map[string]struct{ body, want string }{
		"insert conditional use": {"fn F(values: ref mut list[Token], tok: Token) Result[bool, CollectionError] {\n    let ok := try values.Insert(0, <-tok)\n    Sink(<-tok)\n    return Ok(ok)\n}\n", "moved into Insert only when it returns Ok(true)"},
		"add conditional use":    {"fn F(values: ref mut set[Token], tok: Token) Result[bool, CollectionError] {\n    let ok := try values.Add(<-tok)\n    Sink(<-tok)\n    return Ok(ok)\n}\n", "moved into Add only when it returns Ok(true)"},
		"add needs move":         {"fn F(values: ref mut set[Token], tok: Token) Result[bool, CollectionError] {\n    let ok := try values.Add(tok)\n    return Ok(ok)\n}\n", "cannot copy move-only value tok"},
		"insert element type":    {"fn F(values: ref mut list[Token]) Result[bool, CollectionError] {\n    let ok := try values.Insert(0, 5)\n    return Ok(ok)\n}\n", "Insert value must be Token"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, mapUpsertPrelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}
