package sema

import (
	"strings"
	"testing"
)

func transactionErrors(t *testing.T, body string) string {
	t.Helper()
	joined := ""
	for _, err := range analyzeSourceRaw(t, "module main\n\nfn Transform(->value: int[]) int[] {\n    return value\n}\n\n"+body+"\nfn main() int {\n    return 0\n}\n") {
		joined += err.Error() + "\n"
	}
	return joined
}

// MD-135 transactional Append of a move-only, non-trivially destructible
// element: a <- source is committed only on acceptance. The success edge
// (continuation of a bodyless try, the Ok arm) sees it unavailable; the
// Append's own Err handler and Err arm see it available and may retry;
// a fresh temporary and a copyable element keep their ordinary semantics
// (T01, T06, T15, T21-T24, T26).
// Rules: rules/collections/collections.md — § 6.7A(2)-(5).
func TestTransactionalAppendAcceptsOnSuccess(t *testing.T) {
	valid := `fn Valid() Result[uint, CollectionError] {
    let mut outer: int[][]
    let mut inner: int[]
    try inner.Append(1)
    match outer.Append(<-inner) {
        Ok => {
        }
        Err(error) => {
            discard error
            let count := inner.Len
            discard count
            try outer.Append(<-inner)
        }
    }
    let mut again: int[]
    try outer.Append(<-again) {
        Err(error) => {
            discard error
            let size := again.Len
            discard size
            return Err(CollectionError.AllocationFailed)
        }
    }
    let mut plain: int[]
    try plain.Append(7)
    let copied := 3
    try plain.Append(copied)
    let still := copied
    discard still
    try outer.Append(Transform(<-plain))
    return Ok(outer.Len)
}
`
	if joined := transactionErrors(t, valid); joined != "" {
		t.Fatalf("acceptance-based Append rejected:\n%s", joined)
	}
	if plan, ok := (&Analyzer{}).ResolvedCollectionTransactionOf(nil); ok || plan.Move != nil {
		t.Fatal("nil call has no transaction")
	}
}

// Uses that need acceptance to have failed, or that ignore a committed
// move, are rejected: the Ok arm and the continuation of a bodyless try see
// the source unavailable, a continuing handler leaves it conditionally
// available, a named move-only source needs <-, and an independently
// completed nested move is never restored by the Append failure (T10, T18,
// T21, T24, T27).
// Rules: rules/collections/collections.md — § 6.7A(3)-(5); rules/memory/ownership.md — §§ 20–21.
func TestTransactionalAppendRejectsUnavailableUses(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"ok arm":             {"fn F() void {\n    let mut outer: int[][]\n    let mut inner: int[]\n    match outer.Append(<-inner) {\n        Ok => {\n            discard inner.Len\n        }\n        Err(error) => {\n            discard error\n        }\n    }\n}\n", "inner"},
		"bodyless try":       {"fn F() Result[uint, CollectionError] {\n    let mut outer: int[][]\n    let mut inner: int[]\n    try outer.Append(<-inner)\n    return Ok(inner.Len)\n}\n", "inner"},
		"continuing handler": {"fn F() uint {\n    let mut outer: int[][]\n    let mut inner: int[]\n    try outer.Append(<-inner) {\n        Err(error) => {\n            discard error\n        }\n    }\n    return inner.Len\n}\n", "inner"},
		"missing move":       {"fn F() Result[uint, CollectionError] {\n    let mut outer: int[][]\n    let mut inner: int[]\n    try outer.Append(inner)\n    return Ok(outer.Len)\n}\n", "use explicit move syntax <-"},
		"nested move kept":   {"fn F() void {\n    let mut outer: int[][]\n    let mut inner: int[]\n    try outer.Append(Transform(<-inner)) {\n        Err(error) => {\n            discard error\n            discard inner.Len\n        }\n    }\n}\n", "inner"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := transactionErrors(t, tc.body)
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("missing %q in:\n%s", tc.want, joined)
			}
		})
	}
}

// A bare Ok or Err is the Result variant pattern, including Ok for
// Result[void, E], and a binding of another name stays a catch-all.
// Rules: rules/control-flow/flowcontrol_match.md — § 8(1), (4).
func TestBareResultVariantPatterns(t *testing.T) {
	valid := "module main\n\nfn Make() Result[void, CollectionError] {\n    return Ok()\n}\n\nfn F() int {\n    match Make() {\n        Ok => {\n            return 1\n        }\n        Err => {\n            return 2\n        }\n    }\n}\n\nfn main() int {\n    return F()\n}\n"
	if errs := analyzeSourceRaw(t, valid); len(errs) != 0 {
		t.Fatalf("bare Ok/Err patterns rejected: %v", errs)
	}
}

// MD-135 § 6.7A(6), collections.md § 13.10 amendment: list.Append uses the
// same acceptance-based ownership as T[].Append. The Err handler sees the
// `<-` source available, the continuation and the Ok arm see it moved, and a
// named move-only source still needs `<-` (T32-T34 for list.Append).
func TestListAppendAcceptanceOwnership(t *testing.T) {
	valid := "fn Valid() Result[void, CollectionError] {\n    let mut values: list[int[]]\n    let mut inner: int[]\n    try values.Append(<-inner) {\n        Err(error) => {\n            discard error\n            let size := inner.Len\n            discard size\n            return Err(CollectionError.AllocationFailed)\n        }\n    }\n    let mut later: int[]\n    match values.Append(<-later) {\n        Ok => {\n        }\n        Err(error) => {\n            discard error\n            discard later.Len\n        }\n    }\n    return Ok()\n}\n"
	if joined := transactionErrors(t, valid); joined != "" {
		t.Fatalf("acceptance-based list.Append rejected:\n%s", joined)
	}
	for name, tc := range map[string]struct{ body, want string }{
		"bodyless try": {"fn F() Result[uint, CollectionError] {\n    let mut values: list[int[]]\n    let mut inner: int[]\n    try values.Append(<-inner)\n    return Ok(inner.Len)\n}\n", "inner"},
		"ok arm":       {"fn F() void {\n    let mut values: list[int[]]\n    let mut inner: int[]\n    match values.Append(<-inner) {\n        Ok => {\n            discard inner.Len\n        }\n        Err(error) => {\n            discard error\n        }\n    }\n}\n", "inner"},
		"missing move": {"fn F() Result[void, CollectionError] {\n    let mut values: list[int[]]\n    let mut inner: int[]\n    try values.Append(inner)\n    return Ok()\n}\n", "use explicit move syntax <-"},
	} {
		t.Run(name, func(t *testing.T) {
			if joined := transactionErrors(t, tc.body); !strings.Contains(joined, tc.want) {
				t.Fatalf("missing %q in:\n%s", tc.want, joined)
			}
		})
	}
}
