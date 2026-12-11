package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Hover over a union binding use shows the Sema-recorded union state —
// possibly empty, a proven active variant with its provenance, or an
// initialized value without a proven variant — and hover over `match` shows
// the exhaustiveness decision, the reachable empty state and its arm, and a
// reachable-state proof.
// Rules: rules/declarations/unions.md — §§ 7.1, 8.1, 10.1–10.4; rules/control-flow/flowcontrol_match.md — § 5; rules/tooling/lsp.md — "Hover".
func TestUnionStateAndMatchCoverageHover(t *testing.T) {
	text := `module main

type State union {
    Idle(int),
    Busy(bool),
}

fn Pick(flag: bool) State {
    if flag {
        return State.Idle(0)
    }
    return State.Busy(false)
}

fn Probe(flag: bool) int {
    let mut state: State
    if state is empty {
        state = State.Idle(1)
    }
    let picked := Pick(flag)
    if picked is Idle {
        discard picked
    }
    let fixed := State.Busy(true)
    let n := match fixed {
        Busy(_) => { 1 }
        _ => { 2 }
    }
    return n
}

fn Empty() int {
    let mut state: State
    return match state {
        empty => { 0 }
        Idle(k) => { k }
        Busy(_) => { 1 }
    }
}
`
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	cases := []struct {
		marker string
		skip   int
		want   []string
	}{
		{"state is empty", 0, []string{"**Union state**", "`state` may still be empty here (declared at 16:13", "not a variant"}},
		{"picked is Idle", 0, []string{"`picked` holds a `State` value; no variant is proven active here"}},
		{"discard picked", 8, []string{"active variant: `Idle` (from the `is Idle` test at 21:"}},
		{"match fixed", 0, []string{"**Match coverage**", "exhaustive over `State` (union subject)", "unguarded cases: `Busy`", "catch-all covers", "proven active variant `Busy` of `fixed` (from its construction at 24:"}},
		{"match state", 0, []string{"exhaustive over `State`", "unguarded cases: `Idle`, `Busy`", "the subject may still be empty; the `empty` arm covers that state"}},
		{"match state", 6, []string{"`state` may still be empty here (declared at 33:13"}},
	}
	for _, test := range cases {
		idx := strings.Index(text, test.marker)
		if idx < 0 {
			t.Fatalf("marker %q missing", test.marker)
		}
		hover, ok := hoverForSource(uri, text, offsetPosition(text, idx+test.skip))
		if !ok {
			t.Fatalf("%q: no hover", test.marker)
		}
		for _, want := range test.want {
			if !strings.Contains(hover.Contents.Value, want) {
				t.Errorf("%q+%d: hover lacks %q:\n%s", test.marker, test.skip, want, hover.Contents.Value)
			}
		}
	}
}
