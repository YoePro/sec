package sema

import (
	"strings"
	"testing"
)

// TestSelectDistinctReceiverFields are separate exclusive capabilities even
// when their canonical storage Places share an aggregate root.
// Rules: rules/concurrency/select.md — §41(1–2);
// rules/memory/borrowing.md — Place overlap.
func TestSelectDistinctReceiverFields(t *testing.T) {
	_, _, errors := analyzeSelectPlans(t, `module main
 type Pair struct { left: Receiver[int], right: Receiver[int] }
 fn Probe(pair: ref mut Pair) void {
  select {
   left := pair.left.Receive() => { discard left }
   right := pair.right.Receive() => { discard right }
   default => {}
  }
 }
 `)
	assertSemaErrors(t, errors, nil)
}

// TestSelectEndpointPlaceConflicts compares projected capabilities, retaining
// direct-binding conflicts while separating disjoint fields/constant indexes.
// Rules: rules/concurrency/select.md — §41; rules/memory/borrowing.md — Place overlap.
func TestSelectEndpointPlaceConflicts(t *testing.T) {
	for _, tc := range []struct {
		name, declarations, params, preamble, first, second string
		conflict                                            bool
	}{
		{name: "distinct_sender_fields", declarations: "type Pair struct { left: Sender[int], right: Sender[int] }", params: "pair: ref mut Pair", first: "pair.left.Send(1)", second: "pair.right.Send(2)"},
		{name: "same_sender_field", declarations: "type Pair struct { left: Sender[int], right: Sender[int] }", params: "pair: ref mut Pair", first: "pair.left.Send(1)", second: "pair.left.Send(2)", conflict: true},
		{name: "same_field", declarations: "type Pair struct { left: Receiver[int], right: Receiver[int] }", params: "pair: ref mut Pair", first: "pair.left.Receive()", second: "pair.left.Receive()", conflict: true},
		{name: "distinct_indexes", params: "pair: ref mut Receiver[int][2]", first: "pair[0].Receive()", second: "pair[1].Receive()"},
		{name: "same_index", params: "pair: ref mut Receiver[int][2]", first: "pair[0].Receive()", second: "pair[0].Receive()", conflict: true},
		{name: "unknown_indexes", params: "pair: ref mut Receiver[int][2], left: int, right: int", first: "pair[left].Receive()", second: "pair[right].Receive()", conflict: true},
		{name: "known_alias", declarations: "type Pair struct { left: Receiver[int], right: Receiver[int] }", params: "pair: ref mut Pair", preamble: "let alias := ref pair.left\n", first: "pair.left.Receive()", second: "alias.Receive()", conflict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\n" + tc.declarations + "\nfn Probe(" + tc.params + ") void {\n" + tc.preamble + "select { first := " + tc.first + " => { discard first }\n second := " + tc.second + " => { discard second }\n default => {} } }"
			a, statements, errors := analyzeSelectPlans(t, source)
			if !tc.conflict {
				assertSemaErrors(t, errors, nil)
			} else {
				if len(errors) != 1 || !strings.Contains(errors[0].Message, "used by more than one branch") || errors[0].PreviousLine == 0 {
					t.Fatalf("missing projected resource conflict: %+v", errors)
				}
			}
			if _, ok := a.ResolvedSelectOf(statements[0]); ok == tc.conflict {
				t.Fatalf("wrong plan publication: %v", ok)
			}
		})
	}
}

// TestSelectIndexedReceiverPreparesOnce keeps nested ordinary moves in operand
// evaluation definite without inferring the receiver a second time for lookup.
// Rules: rules/concurrency/select.md — §§7,41–42; rules/memory/copy_move.md — §10.
func TestSelectIndexedReceiverPreparesOnce(t *testing.T) {
	_, _, errors := analyzeSelectPlans(t, `module main
 type Message struct { value: ref mut int }
 fn Position(message: Message) int { discard message
 return 0 }
 fn Probe(pair: ref mut Receiver[int][2], message: Message) void {
  select { value := pair[Position(<-message)].Receive() => { discard value }
   default => {} }
 }
 `)
	assertSemaErrors(t, errors, nil)
}
