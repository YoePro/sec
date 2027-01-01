package sema

import "testing"

// TestConstrainedParts covers mutable access to, and checked writes of, parts
// of constrained values: whole and shared borrows and length-only elements are
// fine, every route to ordinary mutable access of a part under a contract over
// its value is not, a handled failed write keeps its source, and the failure
// model follows try, @noPanic and compile-time evaluation.
// Rules: rules/types/contracts.md — §§ 17.1, 17.2, 17.4; rules/memory/borrowing.md — § 38.
func TestConstrainedParts(t *testing.T) {
	checkSourceMatrix(t, "sema/constrained_parts")
}

// TestPartialWritePlans reads the checks of writes inside nested constrained
// values: the innermost container first, each with the index of the contract in
// the declaration that wrote it, and nothing for a contract the write cannot
// break.
// Rules: rules/types/contracts.md — §§ 17.1(2), 17.1(6), 17.3.
func TestPartialWritePlans(t *testing.T) {
	a, failures := analyzeSourceWithAnalyzer(t, `module main
type Ids int[3] notEmpty unique
type Named Ids maxLen 3
type Rows Named[2] unique
type Pair int[2] notEmpty
fn Use(rows: ref mut Rows, pair: ref mut Pair, i: int) void {
    rows[i][1] = 4
    pair[0] = 1
}
`)
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	if len(a.partialWrites) != 1 {
		t.Fatalf("plans = %d, want only the write under unique contracts", len(a.partialWrites))
	}
	for statement := range a.partialWrites {
		plan, _ := a.ResolvedPartialWriteOf(statement)
		if len(plan.Containers) != 2 {
			t.Fatalf("containers = %+v", plan.Containers)
		}
		for index, want := range []struct {
			name        string
			declaration int
			container   string
		}{{"Named", 1, "rows[i]"}, {"Rows", 0, "rows"}} {
			got := plan.Containers[index]
			if got.Type.Name != want.name || len(got.Predicates) != 1 || got.Predicates[0].Kind != "Unique" ||
				got.Predicates[0].DeclarationIndex != want.declaration || got.Unavailable != "" {
				t.Errorf("container %d = %s %+v", index, got.Type.Name, got.Predicates)
			}
			if got.Container.String() != want.container && got.Container.String() != "("+want.container+")" {
				t.Errorf("container %d is %s", index, got.Container.String())
			}
		}
	}
}
