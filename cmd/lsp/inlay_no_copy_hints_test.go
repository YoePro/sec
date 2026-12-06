package main

import (
	"strings"
	"testing"
)

const noCopyHintSource = `module main

type Point struct {
	X: int,
	Y: int,
}

type Shape union {
	Dot(Point)
	Empty
}

fn Take(point: Point, count: int) int { return point.X + count }

fn Use(shape: Shape) int {
	let origin := Point { X: 1, Y: 2 }
	let duplicate := origin
	let count := 3
	let again := count
	let total := Take(origin, again)
	let x := match shape {
		Dot(point) => point.X
		Empty => 0
	}
	return total + x + duplicate.Y
}
`

// Sec has no semantically copyable classification, so no inlay hint marks a
// copy: trivial copies at bindings, call arguments and match bindings stay
// unannotated with every hint category switched on.
// Rules: rules/tooling/lsp.md — § 17(3), § 17(4); rules/memory/copy_move.md — § 3.3.
func TestInlayHintsShowNoCopyHints(t *testing.T) {
	hints := inlayHintsForSource("file:///tmp/no_copy.sec", noCopyHintSource, allLines(), defaultInlayHintSettings())
	if len(hints) == 0 {
		t.Fatal("no inlay hints at all; the source did not analyze")
	}
	for _, hint := range hints {
		if strings.Contains(strings.ToLower(hint.Label), "copy") {
			t.Fatalf("copy hint %q at %d:%d", hint.Label, hint.Position.Line, hint.Position.Character)
		}
	}
}
