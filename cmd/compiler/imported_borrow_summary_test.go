package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestImportedFunctionsKeepBorrowFacts checks that a caller learns from a
// function of another module what a returned reference refers to and where a
// closure it passed is kept.
// Rules: rules/memory/lifetime_analysis.md — § 28 "Separate compilation and summaries";
// rules/memory/borrowing.md — § 28(3)-(4); rules/declarations/lambda-functions.md — §§ 23-24.
func TestImportedFunctionsKeepBorrowFacts(t *testing.T) {
	const library = `module held

type Button struct { cb: fn() int }

fn Zero() int { return 0 }
fn Put(b: ref mut Button, f: fn() int) void { b.cb = f }
fn First(a: ref int, b: ref int) ref int {
    discard b
    return a
}
fn Wrap(f: fn() int) fn() int {
    let wrapped := capture(f) fn() int { return f() + 1 }
    return wrapped
}
type Pair struct {
    A: ref int,
    B: ref int,
}
interface Chooser {
    fn Choose(a: ref int, b: ref int) ref int
}
type Left struct { n: int }
impl Left implements Chooser {
    fn Choose(a: ref int, b: ref int) ref int {
        discard b
        return a
    }
}
fn Any[T](r: ref T) ref T { return r }
fn MakePair(a: ref int, b: ref int) Pair { return Pair { A: a, B: b } }
fn Tail(s: ref int[], n: int) ref int[] {
    if n < 1 || s.Len < 2u { return s }
    return Tail(ref s[1..], n - 1)
}
`
	for name, test := range map[string]struct{ body, want string }{
		"returned reference": {`    let first := held.First(ref n, ref m)
    n = 2
    return *first`, "n"},
		"other argument": {`    let first := held.First(ref n, ref m)
    m = 2
    return *first + m`, ""},
		"generic": {`    let same := held.Any(ref n)
    n = 2
    return *same + m`, "n"},
		"function value": {`    let pick := held.First
    let first := pick(ref n, ref m)
    n = 2
    return *first`, "n"},
		"interface": {`    let left := held.Left { n: 1 }
    let chooser: ref held.Chooser := ref left
    let first := chooser.Choose(ref n, ref m)
    n = 2
    return *first`, "n"},
		"aggregate part": {`    let part := held.MakePair(ref n, ref m).B
    m = 2
    return *part`, "m"},
		"other aggregate part": {`    let part := held.MakePair(ref n, ref m).B
    n = 2
    return *part + n`, ""},
		"narrowing recursion": {`    let mut a: int[4] := [1, 2, 3, 4]
    let tail := held.Tail(ref a[..], n)
    a[0] = 2
    n = 2
    m = 2
    return tail[0]`, "a[0]"},
		"kept closure": {`    let mut button := held.Button { cb: held.Zero }
    held.Put(ref mut button, capture(ref n) fn() int { return *n })
    n = 2
    return button.cb() + m`, "n"},
		"kept closure after last use": {`    let mut button := held.Button { cb: held.Zero }
    held.Put(ref mut button, capture(ref n) fn() int { return *n })
    let seen := button.cb()
    n = 2
    m = 3
    return seen + n + m`, ""},
		"wrapped closure": {`    let wrapped := held.Wrap(capture(ref n) fn() int { return *n })
    n = 2
    return wrapped() + m`, "n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeModuleFiles(t, dir, map[string]string{
				".sec/sec.toml": projectMoveManifest,
				"held/held.sec": library,
				"main.sec":      "module main\n\nimport \"held\"\n\nfn main() int {\n    let mut n := 1\n    let mut m := 1\n" + test.body + "\n}\n",
			})
			_, stderr, code := runCLIForDiagnostics(t, "check", filepath.Join(dir, "main.sec"))
			if test.want == "" {
				if strings.Contains(stderr, "error") && !strings.Contains(stderr, "0 errors") {
					t.Fatalf("want no error, got %s", stderr)
				}
				return
			}
			if code == 0 || !strings.Contains(stderr, "cannot assign to "+test.want+" ") {
				t.Fatalf("want the write to %s rejected, got %d %s", test.want, code, stderr)
			}
		})
	}
}
