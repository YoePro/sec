package sema

import (
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestResolvedSelectPreparationPlan retains exact contracts for represented
// primitives without manufacturing support for unrepresented process/IPC APIs.
// Rules: rules/concurrency/select.md — §§10–29,30–34,42,58;
// rules/compiler/semantic_ir.md — §80(11).
func TestResolvedSelectPreparationPlan(t *testing.T) {
	for _, tc := range []struct {
		name, declarations, params, operation, result string
		kind                                          SelectCandidateKind
		roles                                         []SelectOperandRole
		action                                        SelectOwnershipAction
	}{
		{"receive", "", "rx: ref mut Receiver[int]", "value := rx.Receive() => { discard value }", "Option[int]", SelectChannelReceive, []SelectOperandRole{SelectOperandReceiver}, ""},
		{"send_copy", "", "tx: ref mut Sender[int]", "value := tx.Send(1, 2) => { discard value }", "ChannelSendResult[int]", SelectChannelSend, []SelectOperandRole{SelectOperandReceiver, SelectOperandMessage, SelectOperandLifetime}, ""},
		{"send_contextual_rune", "", "tx: ref mut Sender[rune]", "value := tx.Send('x') => { discard value }", "ChannelSendResult[rune]", SelectChannelSend, []SelectOperandRole{SelectOperandReceiver, SelectOperandMessage}, ""},
		{"send_move", "type Message struct { value: ref mut int }\n", "tx: ref mut Sender[Message], message: Message", "value := tx.Send(<-message) => { discard value }", "ChannelSendResult[Message]", SelectChannelSend, []SelectOperandRole{SelectOperandReceiver, SelectOperandMessage}, SelectOwnershipMove},
		{"revocable_move", "type Message struct { value: ref mut int }\n", "tx: ref mut Sender[Message], message: Message", "value := tx.SendRevocable(<-message) => { discard value }", "ChannelRevocableSendResult[Message]", SelectChannelSendRevocable, []SelectOperandRole{SelectOperandReceiver, SelectOperandMessage}, SelectOwnershipMove},
		{"observer", "", "observer: ProcessObserver", "value := observer.Wait() => { discard value }", "ProcessStatus", SelectProcessObserverWait, []SelectOperandRole{SelectOperandReceiver}, ""},
		{"await", "", "work: Task[int]", "value := await work => { discard value }", "TaskOutcome[int]", SelectTaskAwait, []SelectOperandRole{SelectOperandHandle}, SelectOwnershipAwait},
		{"task_join", "", "work: Task[int]", "join work => {}", "void", SelectTaskJoin, []SelectOperandRole{SelectOperandHandle}, SelectOwnershipJoin},
		{"thread_join", "", "worker: Thread[int]", "join worker => {}", "void", SelectThreadJoin, []SelectOperandRole{SelectOperandHandle}, SelectOwnershipJoin},
		{"after", "", "", "after 0<selecttick> => {}", "void", SelectAfter, []SelectOperandRole{SelectOperandDuration}, ""},
		{"default", "", "", "default => {}", "void", SelectDefault, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\n" + tc.declarations + "fn Probe(" + tc.params + ") void {\nselect {\n" + tc.operation + "\n}\n}\n"
			a, statements, errors := analyzeSelectPlans(t, source)
			assertSemaErrors(t, errors, nil)
			plan, ok := a.ResolvedSelectOf(statements[0])
			if !ok || len(plan.Candidates) != 1 {
				t.Fatalf("missing plan: %+v", plan)
			}
			candidate := plan.Candidates[0]
			if candidate.Branch != statements[0].Branches[0] || candidate.Kind != tc.kind || typeDisplayName(candidate.Result) != tc.result {
				t.Fatalf("wrong branch identity/contract: %+v", candidate)
			}
			if len(candidate.Operands) != len(tc.roles) {
				t.Fatalf("wrong operands: %+v", candidate.Operands)
			}
			for i, operand := range candidate.Operands {
				if operand.Role != tc.roles[i] || operand.Expression == nil || operand.Type.Kind == InvalidType {
					t.Fatalf("unresolved/misordered operand: %+v", operand)
				}
			}
			if tc.action == "" {
				if len(candidate.Ownership) != 0 {
					t.Fatal("fabricated ownership action", candidate.Ownership)
				}
			} else if len(candidate.Ownership) != 1 || candidate.Ownership[0].Action != tc.action || candidate.Ownership[0].Type.Kind == InvalidType {
				t.Fatal("wrong conditional ownership action", candidate.Ownership)
			}
			if tc.action != "" {
				originalName := candidate.Ownership[0].Type.Name
				candidate.Ownership[0].Type.Name = "changed"
				candidate.Ownership[0].Action = "changed"
				if tc.action == SelectOwnershipMove {
					candidate.Ownership[0].Type.Fields[0].Type.Element.Name = "changed"
				}
				again, _ := a.ResolvedSelectOf(statements[0])
				if again.Candidates[0].Ownership[0].Type.Name != originalName || again.Candidates[0].Ownership[0].Action != tc.action {
					t.Fatal("consumer mutated canonical ownership facts")
				}
				if tc.action == SelectOwnershipMove && again.Candidates[0].Ownership[0].Type.Fields[0].Type.Element.Name != "int" {
					t.Fatal("consumer mutated nested ownership type")
				}
			}
			if plan.MayWait != (tc.kind != SelectDefault && tc.kind != SelectAfter) || plan.HasTimeout != (tc.kind == SelectAfter) || (plan.DefaultIndex == 0) != (tc.kind == SelectDefault) {
				t.Fatalf("wrong source wait/default/timeout facts: %+v", plan)
			}
			if tc.name == "send_contextual_rune" && candidate.Operands[1].Type.Kind != RuneType {
				t.Fatal("lost contextual rune shaping")
			}
		})
	}
}

// TestResolvedSelectOrderAndSnapshot proves source order is not normalized or
// deduplicated and returned semantic data cannot mutate subsequent consumers.
// Rules: rules/concurrency/select.md — §§5,25,42; rules/tooling/lsp.md — Snapshots.
func TestResolvedSelectOrderAndSnapshot(t *testing.T) {
	a, statements, errors := analyzeSelectPlans(t, `module main
fn Probe(rx: ref mut Receiver[int], observer: ProcessObserver) void {
 select {
  first := observer.Wait() => { discard first }
  value := rx.Receive() => { discard value }
  repeated := observer.Wait() => { discard repeated }
  default => {}
 }
}
`)
	assertSemaErrors(t, errors, nil)
	plan, ok := a.ResolvedSelectOf(statements[0])
	if !ok || len(plan.Candidates) != 4 || plan.DefaultIndex != 3 || plan.MayWait || plan.HasTimeout {
		t.Fatal(plan)
	}
	for i, kind := range []SelectCandidateKind{SelectProcessObserverWait, SelectChannelReceive, SelectProcessObserverWait, SelectDefault} {
		if plan.Candidates[i].Kind != kind || plan.Candidates[i].Branch != statements[0].Branches[i] {
			t.Fatal("lost source order", plan)
		}
	}
	before, _ := a.ResolvedSelectOf(statements[0])
	plan.Candidates[1].Result.TypeArgs[0].Name = "changed"
	plan.Candidates[1].Operands[0].Type.Element.TypeArgs[0].Name = "changed"
	plan.Candidates[1].Operands[0].Role = SelectOperandMessage
	plan.Candidates[0].Kind = SelectDefault
	after, _ := a.ResolvedSelectOf(statements[0])
	if !reflect.DeepEqual(before, after) {
		t.Fatal("consumer mutated canonical plan")
	}
	p := parser.New(lexer.NewWithFile("module main\nfn Empty() void {}\n", "select-plan.sec"))
	a.Analyze(p.ParseProgram())
	if _, ok := a.ResolvedSelectOf(statements[0]); ok {
		t.Fatal("old plan survived another analysis")
	}
	if _, ok := (*Analyzer)(nil).ResolvedSelectOf(statements[0]); ok {
		t.Fatal("nil analyzer published a plan")
	}
}

// TestInvalidSelectHasNoPreparationPlan rejects invalid operation eligibility,
// duplicate resources, bad timeout types and invalid selected bodies.
// Rules: rules/concurrency/select.md — §§12,30,41,54,58.
func TestInvalidSelectHasNoPreparationPlan(t *testing.T) {
	for _, body := range []string{
		"rx.TryReceive() => {}",
		"a := rx.Receive() => { discard a }\nb := rx.Receive() => { discard b }",
		"after \"wrong\" => {}",
		"value := rx.Receive() => { discard missing }",
	} {
		a, statements, errors := analyzeSelectPlans(t, "module main\nfn Probe(rx: ref mut Receiver[int]) void {\nselect {\n"+body+"\n}\n}\n")
		if len(errors) == 0 {
			t.Fatal("invalid select accepted", body)
		}
		if _, ok := a.ResolvedSelectOf(statements[0]); ok {
			t.Fatal("invalid select acquired a plan", body)
		}
	}
}

// analyzeSelectPlans retains the exact parsed identities queried by consumers.
// Rules: rules/compiler/semantic_ir.md — §80(11); rules/tooling/lsp.md — Snapshots.
func analyzeSelectPlans(t *testing.T, source string) (*Analyzer, []*ast.SelectStatement, []Error) {
	t.Helper()
	p := parser.New(lexer.NewWithFile(source+"\n"+selectDurationUnits(t), "select-plan.sec"))
	program := p.ParseProgram()
	if errors := p.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	a := NewAnalyzer()
	errors := a.Analyze(program)
	var statements []*ast.SelectStatement
	_ = walk.Inspect(program, func(node any) error {
		if statement, ok := node.(*ast.SelectStatement); ok {
			statements = append(statements, statement)
		}
		return nil
	})
	if len(statements) == 0 {
		t.Fatal("test contains no select")
	}
	return a, statements, errors
}
