package main

import (
	"strings"
	"testing"
)

const matchBindingHoverSource = `module main

type Handle struct {
    id: int,
}

impl Handle {
    free {
    }
}

type Figure union {
    Owned(Handle),
    Pair { left: Handle, size: int },
    Count(int),
}

fn Take(->h: Handle) int {
    return h.id
}

fn Consume(figure: Figure, limit: int) int {
    match figure {
        Owned(first) where limit > 3 => {
            return Take(<-first)
        }
        Owned(second) => {
            return Take(<-second)
        }
        Pair { left: ref part, size: amount } => {
            return part.id + amount
        }
        Count(count) => {
            return count
        }
    }
}

fn Change(figure: ref mut Figure) void {
    match figure {
        Owned(ref mut inner) => {
            inner.id = 4
        }
        _ => {
        }
    }
}

fn Later(figure: Figure, limit: int) int {
    match figure {
        Owned(taken) where limit > 3 => {
            discard Take(<-taken)
        }
        _ => {
        }
    }
    return Check(ref figure)
}

fn Check(figure: ref Figure) int {
    return 1
}
`

// TestMatchBindingHover checks the type and mode of every binding form, the
// prospective wording of a guarded move, and that a use after a match that may
// have moved the payload names the moving arm.
// Rules: rules/tooling/lsp.md — § 20.5(2)–(4).
func TestMatchBindingHover(t *testing.T) {
	const uri = "file:///tmp/match_binding_hover.sec"
	for _, row := range []struct {
		at, name string
		want     []string
	}{
		{"Owned(first)", "first", []string{"type: `Handle`", "moves payload if this arm is selected, after its guard succeeds"}},
		{"Owned(second)", "second", []string{"type: `Handle`", "moves payload if this arm is selected"}},
		{"left: ref part", "part", []string{"`ref Handle`", "binding mode: shared borrow"}},
		{"size: amount", "amount", []string{"type: `int`", "binding mode: copy"}},
		{"Count(count)", "count", []string{"type: `int`", "binding mode: copy"}},
		{"ref mut inner", "inner", []string{"`ref mut Handle`", "binding mode: mutable borrow"}},
	} {
		offset := strings.Index(matchBindingHoverSource, row.at) + strings.Index(row.at, row.name)
		hover, ok := hoverForSource(uri, matchBindingHoverSource, offsetPosition(matchBindingHoverSource, offset))
		if !ok {
			t.Errorf("%s: no hover", row.name)
			continue
		}
		for _, want := range row.want {
			if !strings.Contains(hover.Contents.Value, want) {
				t.Errorf("%s: %q lacks %q", row.name, hover.Contents.Value, want)
			}
		}
		if row.name == "second" && strings.Contains(hover.Contents.Value, "guard") {
			t.Errorf("unguarded binding mentions a guard: %s", hover.Contents.Value)
		}
	}
	found := false
	for _, d := range analyze(uri, matchBindingHoverSource) {
		if len(d.RelatedInformation) == 0 {
			t.Errorf("no related arm: %+v", d)
		}
		found = found || strings.Contains(d.Message, "figure")
	}
	if !found {
		t.Error("the use after a conditionally moving match is not reported")
	}
}
