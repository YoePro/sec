package sema

import (
	"strings"
	"testing"
)

const mapUpsertPrelude = `module main

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Sink(-> t: Token) void {
    discard t
}

fn Wrap(-> t: Token) Token {
    return t
}

`

// MD-135 map indexed upsert value transfer: `try users[id] <- user` accepts
// the moved value only on the committed insertion or replacement, so the
// directly moved source is unavailable after success and still owned in the
// upsert's own Err handler, where it can be consumed; a transfer an operand
// call completed on its own is not rolled back by the upsert failure; and the
// key is never consumed (MD-135 T43-T46; collections.md §§ 6.7A(4)-(6), 14.5).
//
// Rules:
//   - rules/collections/collections.md — §§ 6.7A(4)–(6), 14.5
func TestMapUpsertValueTransfer(t *testing.T) {
	valid := mapUpsertPrelude + `fn Propagated(users: ref mut map[int, Token], user: Token) Result[void, CollectionError] {
    try users[1] <- user
    return Ok()
}

fn Handled(users: ref mut map[int, Token], user: Token) void {
    try users[1] <- user {
        Err(_) => {
            Sink(<-user)
        }
    }
}

fn KeyKept(users: ref mut map[int, Token], key: int, user: Token) Result[int, CollectionError] {
    try users[key] <- user
    return Ok(key)
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("map upsert value transfers rejected: %v", errors)
	}
	for name, check := range map[string]struct{ body, want string }{
		"moved after success":   {"fn F(users: ref mut map[int, Token], user: Token) Result[void, CollectionError] {\n    try users[1] <- user\n    Sink(<-user)\n    return Ok()\n}\n", "use of moved value user"},
		"operand transfer kept": {"fn F(users: ref mut map[int, Token], user: Token) void {\n    try users[1] = Wrap(<-user) {\n        Err(_) => {\n            Sink(<-user)\n        }\n    }\n}\n", "value user was consumed by call here and is no longer available"},
		"upsert needs try":      {"fn F(users: ref mut map[int, Token], user: Token) void {\n    users[1] <- user\n}\n", "can fail with CollectionError and requires try"},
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
