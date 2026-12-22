package sema

import "testing"

// A named view of a view keeps every view it narrows live through its own last
// use, however deep the chain; an empty view keeps nothing live.
//
// Rules: rules/memory/borrowing.md — §§ 8.1(9), 8.1(12), 11.
func TestNestedViewsKeepTheirParentsLive(t *testing.T) {
	const source = `module main
fn Sum(items: ref int[]) int {
    let mut total := 0
    for item in items { total += item }
    return total
}
fn main() int {
    let values := [1, 2, 3]
    let whole := ref values[..]
    let rest := ref whole[1..]
    let last := ref rest[1..]
    let mut total := Sum(last)
    total += 1
    let empty := ref whole[2..<2]
    total += Sum(empty)
    return total
}
`
	a, errs := analyzeSourceWithAnalyzer(t, source)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	first := map[string]int{}
	for _, end := range a.ReferenceLifetimeEnds() {
		if line := end.Before.Line; line != 0 && first[end.Holder] == 0 {
			first[end.Holder] = line
		}
	}
	// `last` is read on line 12, `whole` once more on line 14.
	for holder, line := range map[string]int{"rest": 13, "last": 13, "whole": 15, "empty": 16} {
		if first[holder] != line {
			t.Errorf("%s ends before line %d, want %d", holder, first[holder], line)
		}
	}
}
