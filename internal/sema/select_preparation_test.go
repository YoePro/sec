package sema

import (
	"strings"
	"testing"
)

// TestSelectPreparationBlockingEffects keeps only the candidate wait deferred:
// operand evaluation, timeout evaluation and branch bodies execute ordinarily.
// Rules: rules/concurrency/select.md — §§7(2–7),30(4),42(1–4);
// rules/concurrency/blocking.md — §§3(3),7(1–4);
// rules/foundations/attributes.md — @noBlock verification.
func TestSelectPreparationBlockingEffects(t *testing.T) {
	for _, tc := range []struct {
		name, params, body, blocking string
	}{
		{"candidate_receive", "rx: ref mut Receiver[int]", `select { value := rx.Receive() => { discard value } default => {} }`, ""},
		{"candidate_send", "tx: ref mut Sender[int]", `select { result := tx.Send(1) => { discard result } default => {} }`, ""},
		{"candidate_revocable", "tx: ref mut Sender[int]", `select { result := tx.SendRevocable(1) => { discard result } default => {} }`, ""},
		{"candidate_observer", "observer: ProcessObserver", `select { status := observer.Wait() => { discard status } default => {} }`, ""},
		{"candidate_await", "work: Task[int]", `select { result := await work => { discard result } }`, "select without default"},
		{"candidate_join", "work: Task[int]", `select { join work => {} }`, "select without default"},
		{"message_receive", "tx: ref mut Sender[int], rx: ref mut Receiver[int]", `select { result := tx.Send(try rx.Receive() { None => { return } }) => { discard result } default => {} }`, "Receiver.Receive"},
		{"revocable_message_receive", "tx: ref mut Sender[int], rx: ref mut Receiver[int]", `select { result := tx.SendRevocable(try rx.Receive() { None => { return } }) => { discard result } default => {} }`, "Receiver.Receive"},
		{"lifetime_receive", "tx: ref mut Sender[int], rx: ref mut Receiver[int]", `select { result := tx.Send(1, try rx.Receive() { None => { return } }) => { discard result } default => {} }`, "Receiver.Receive"},
		{"message_observer", "tx: ref mut Sender[ProcessStatus], observer: ProcessObserver", `select { result := tx.Send(observer.Wait()) => { discard result } default => {} }`, "ProcessObserver.Wait"},
		{"message_await", "tx: ref mut Sender[TaskOutcome[int]], work: Task[int]", `select { result := tx.Send(await work) => { discard result } default => {} }`, "await"},
		{"message_try_receive", "tx: ref mut Sender[ChannelTryReceiveResult[int]], rx: ref mut Receiver[int]", `select { result := tx.Send(rx.TryReceive()) => { discard result } default => {} }`, ""},
		{"timeout_receive", "rx: ref mut Receiver[duration]", `select { after try rx.Receive() { None => { return } } => {} }`, "Receiver.Receive"},
		{"body_receive", "rx: ref mut Receiver[int], other: ref mut Receiver[int]", `select { value := rx.Receive() => { discard value
discard other.Receive() } default => {} }`, "Receiver.Receive"},
		{"after_select_receive", "rx: ref mut Receiver[int]", `select { value := rx.Receive() => { discard value } default => {} }
discard rx.Receive()`, "Receiver.Receive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\n@noBlock\nfn Probe(" + tc.params + ") void {\n" + tc.body + "\n}\n"
			analyzer, errors := analyzeSourceWithAnalyzer(t, source)
			violations := 0
			for _, err := range errors {
				if err.ID != "S1116" {
					t.Errorf("unexpected diagnostic %s: %s", err.ID, err.Message)
					continue
				}
				violations++
				cause := tc.blocking
				if cause == "" || !strings.Contains(err.Message, "reachable blocking operation "+cause) {
					t.Errorf("wrong blocking cause: %s", err.Message)
				}
			}
			want := 0
			if tc.blocking != "" {
				want = 1
			}
			if violations != want {
				t.Fatalf("got %d @noBlock violations, want %d: %+v", violations, want, errors)
			}
			graph := analyzer.CallGraph()
			facts := graph.BlockSummary(callGraphNodeIDByName(t, graph, "Probe"))
			if tc.name == "timeout_receive" {
				want = 2 // The enclosing wait and ordinary timeout evaluation.
			}
			if len(facts.DirectEffects) != want {
				t.Fatalf("unexpected blocking effects (candidate must be excluded): %+v", facts.DirectEffects)
			}
			if tc.blocking != "" {
				found := false
				for _, effect := range facts.DirectEffects {
					found = found || effect.Operation == tc.blocking
				}
				if !found {
					t.Fatalf("lost ordinary preparation/body effect %s: %+v", tc.blocking, facts.DirectEffects)
				}
			}
		})
	}
}

const selectPreparationMessage = `module main
type Message struct { view: ref mut int }
fn Take(value: Message) int {
 discard value
 return 1
}
fn Inspect(value: ref Message) void { discard value }
`

// TestSelectPreparationTransfersAreUnconditional checks that ordinary calls in
// later candidate operands consume their arguments before any selected body,
// including earlier bodies and default. This is not a conditional send move.
// Rules: rules/concurrency/select.md — §§7(2),9,39,42(1–4).
func TestSelectPreparationTransfersAreUnconditional(t *testing.T) {
	source := selectPreparationMessage + `
fn Probe(rx: ref mut Receiver[int], tx: ref mut Sender[int], message: Message) void { defer { discard tx }
 select {
  value := rx.Receive() => { discard value
   Inspect(message)
  }
  result := tx.Send(Take(<-message)) => { discard result }
  default => { Inspect(message) }
 }
 Inspect(message)
}
`
	errors := analyzeSourceRaw(t, source)
	if len(errors) != 3 {
		t.Fatalf("want three definite use-after-move diagnostics, got %+v", errors)
	}
	for _, err := range errors {
		if !strings.Contains(err.Message, "message") || !strings.Contains(err.Message, "no longer available") || strings.Contains(err.Message, "possible") {
			t.Errorf("ordinary preparation is not conditional: %+v", err)
		}
	}
}

// TestSelectPreparationSourceOrder makes the second candidate observe the
// first candidate operand's ordinary move, rather than an independent state.
// Rules: rules/concurrency/select.md — §§7(2),42(1–4).
func TestSelectPreparationSourceOrder(t *testing.T) {
	source := selectPreparationMessage + `
fn Probe(first: ref mut Sender[int], second: ref mut Sender[int], message: Message) void {
 select {
  a := first.Send(Take(<-message)) => { discard a }
  b := second.Send(Take(<-message)) => { discard b }
  default => {}
 }
}
`
	errors := analyzeSourceRaw(t, source)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "message") || !strings.Contains(errors[0].Message, "no longer available") {
		t.Fatalf("later operand must observe first operand's move: %+v", errors)
	}
}

// TestSelectCandidateMoveStaysConditional distinguishes primitive ownership
// commit from ordinary argument evaluation. A send that exits its selected
// body leaves the original message available on default and after the select.
// Rules: rules/concurrency/select.md — §§9,15–16,39.
func TestSelectCandidateMoveStaysConditional(t *testing.T) {
	for _, send := range []string{"Send", "SendRevocable"} {
		t.Run(send, func(t *testing.T) {
			source := selectPreparationMessage + `
fn Probe(tx: ref mut Sender[Message], message: Message) void { defer { discard tx }
 select {
  result := tx.` + send + `(<-message) => { discard result
   return
  }
  default => { Inspect(message) }
 }
 Inspect(message)
}
`
			assertSemaErrors(t, analyzeSourceRaw(t, source), nil)
		})
	}
}

// TestSelectPreparationCannotInvalidateCandidate protects an earlier staged
// message from being silently transferred twice by a later ordinary operand.
// Rules: rules/concurrency/select.md — §§9,41–42.
func TestSelectPreparationCannotInvalidateCandidate(t *testing.T) {
	source := selectPreparationMessage + `
fn Probe(first: ref mut Sender[Message], second: ref mut Sender[int], message: Message) void {
 select {
  a := first.Send(<-message) => { discard a }
  b := second.Send(Take(<-message)) => { discard b }
  default => {}
 }
}

`
	errors := analyzeSourceRaw(t, source)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "message") || !strings.Contains(errors[0].Message, "no longer available") {
		t.Fatalf("staged message must not alias an ordinary consumed source: %+v", errors)
	}
}

// TestSelectPreparationNestedContext restores the outer candidate after a
// nested select in an operand's try handler. Only the outer selected send may
// consume message; the ordinary receive happens before selection.
// Rules: rules/concurrency/select.md — §§7–9,39,42.
func TestSelectPreparationNestedContext(t *testing.T) {
	source := selectPreparationMessage + `
fn Probe(tx: ref mut Sender[Message], inner: ref mut Sender[int], rx: ref mut Receiver[int], message: Message) void { defer { discard tx }
 select {
  result := tx.Send(<-message, try rx.Receive() {
   None => {
    select { nested := inner.Send(1) => { discard nested } default => {} }
    return
   }
  }) => { discard result
   return
  }
  default => {}
 }
 Inspect(message)
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, source), nil)
}

// TestSelectPreparationAwaitOwnership distinguishes an ordinary await inside
// send preparation from a primitive await candidate. Only the latter preserves
// the handle on the normally continuing default path.
// Rules: rules/concurrency/select.md — §§9,18–19,39,42;
// rules/concurrency/await.md — §17.
func TestSelectPreparationAwaitOwnership(t *testing.T) {
	for _, candidate := range []bool{false, true} {
		body := `result := tx.Send(await work) => { discard result }`
		if candidate {
			body = `result := await work => { discard result
return }`
		}
		// tx is discarded where the body does not send (S3103, diagnostics.md § 22(5a)).
		prefix := ""
		if candidate {
			prefix = " discard tx"
		}
		source := "module main\nfn Probe(tx: ref mut Sender[TaskOutcome[int]], work: Task[int]) void {" + prefix + "\nselect {\n" + body + "\ndefault => {}\n}\ndetach work discard\n}\n"
		errors := analyzeSourceRaw(t, source)
		if candidate {
			assertSemaErrors(t, errors, nil)
		} else if len(errors) != 1 || !strings.Contains(errors[0].Message, "use of moved value work") || strings.Contains(errors[0].Message, "possible") {
			t.Fatalf("ordinary await must consume the handle on every continuation: %+v", errors)
		}
	}
}
