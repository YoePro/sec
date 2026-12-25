package sema

import (
	"strings"
	"testing"
)

// TestBorrowConflictExplainsWhyItIsLive checks that a conflict names the use
// that keeps the borrow alive and a restructuring that fits it.
// Rules: rules/memory/borrowing.md — § 32(1)-(8).
func TestBorrowConflictExplainsWhyItIsLive(t *testing.T) {
	const prelude = `module main
type Cell struct { v: int, w: int }
type Box struct { r: ref int, name: string }
fn Id(r: ref int) ref int { return r }
`
	for name, test := range map[string]struct{ body, message, label, help string }{
		"later use":          {"let r := ref n\n    n = 2\n    return *r", "cannot assign to n", "r is used here, so its borrow is still needed", "move the last use of r before this access"},
		"member of the name": {"let mut c := Cell { v: 1, w: 2 }\n    let v := ref mut c\n    let k := c.w\n    discard k\n    v.v = 3\n    return n", "cannot read c.w", "v is used here, so", "covers the requested sub-Place"},
		"derived reference":  {"let r := ref n\n    let q := Id(r)\n    n = 2\n    return *q", "cannot assign to n", "q may refer to the same storage and is used here", "move the last use of q before"},
		"next iteration":     {"let r := ref n\n    let mut s := 0\n    while s < 3 {\n        s += *r\n        n = s\n    }\n    return s", "cannot assign to n", "r is used here in the next iteration", "the conflicting borrow|move the last use of r"},
		"deferred use":       {"let r := ref n\n    defer { discard *r }\n    n = 3\n    return 1", "cannot assign to n", "r is used here when the defer or closure runs", ""},
		"discard":            {"let s := \"a\"\n    let v := s[..]\n    discard s\n    discard v.Len\n    return n", "cannot discard s while it is borrowed", "v is used here", "cannot leave or end while a reference still needs it"},
		"structural change":  {"let mut xs: int[]\n    let e := ref xs[0]\n    discard xs.Append(n)\n    return *e", "cannot Append xs", "e is used here", "xs contains xs[0]"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, prelude+"fn F() int {\n    let mut n := 1\n    "+test.body+"\n}\n")
			if len(errors) != 1 {
				t.Fatalf("want one conflict, got %v", errors)
			}
			err := errors[0]
			labels := ""
			for _, related := range err.Related {
				labels += related.Label + "\n"
			}
			helped := false
			for _, help := range strings.Split(test.help, "|") {
				helped = helped || strings.Contains(err.Help, help)
			}
			if !strings.Contains(err.Message, test.message) || !strings.Contains(labels, test.label) || !helped || err.PreviousLine == 0 {
				t.Fatalf("message %q\nhelp %q\nrelated %q", err.Message, err.Help, labels)
			}
		})
	}
}
