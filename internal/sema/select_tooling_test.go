package sema

import (
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
	"sec/internal/parser"
	"testing"
)

// TestSelectMemberContracts shares exact primitive wait eligibility with the
// registry across direct and borrowed endpoints, excluding name lookalikes.
// Rules: rules/concurrency/select.md — §§51,54,58–59.
func TestSelectMemberContracts(t *testing.T) {
	integer := builtinType("int")
	for _, receiver := range []Type{receiverType(integer), senderType(integer), builtinProcessObserverType()} {
		for _, view := range []Type{receiver, {Kind: ReferenceType, Element: &receiver}} {
			for _, member := range CompilerKnownMembersForType(view, false) {
				if member.Selectable != IsSelectableMember(view, member.Name) {
					t.Fatalf("select registry drift: %s.%s", receiver.Name, member.Name)
				}
			}
		}
	}
	for _, name := range []string{"Receive", "Send", "SendRevocable", "Wait", "TryReceive", "TrySend", "TryLock", "TryAcquire", "CancelRequested"} {
		if IsSelectableMember(Type{Name: "Fake", Kind: StructType}, name) {
			t.Fatal("name-only selectability", name)
		}
	}
	for _, name := range []string{"TryReceive", "CancelRequested"} {
		if IsSelectableMember(receiverType(integer), name) {
			t.Fatal("non-waiting operation", name)
		}
	}
	for _, name := range []string{"TrySend", "CancelRequested"} {
		if IsSelectableMember(senderType(integer), name) {
			t.Fatal("non-waiting operation", name)
		}
	}
}

// TestSelectBranchToolingSnapshots publishes exact ordinary results only for
// accepted branches and detaches mutable generic payloads across snapshots.
// Rules: rules/concurrency/select.md — §§54,58–59; rules/tooling/lsp.md — Snapshots.
func TestSelectBranchToolingSnapshots(t *testing.T) {
	source := `module main
fn F(rx: ref mut Receiver[int], tx: ref mut Sender[int]) void {
 select {
  a := rx.Receive() => { discard a }
  b := tx.SendRevocable(1) => { discard b }
  default => {}
 }
}
`
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	a.Analyze(program)
	found := 0
	_ = walk.Inspect(program, func(node any) error {
		branch, ok := node.(*ast.SelectBranch)
		if !ok || branch.Kind != ast.SelectOperationBranch {
			return nil
		}
		info, ok := a.SelectBranchInfoOf(branch)
		if !ok {
			t.Fatalf("missing branch fact: %#v", branch)
		}
		want := "Option[int]"
		if found == 1 {
			want = "ChannelRevocableSendResult[int]"
		}
		if typeDisplayName(info.Result) != want {
			t.Fatalf("wrong branch result %s", typeDisplayName(info.Result))
		}
		info.Result.TypeArgs[0].Name = "mutated"
		again, _ := a.SelectBranchInfoOf(branch)
		if typeDisplayName(again.Result) != want {
			t.Fatal("query mutated analyzed branch")
		}
		found++
		return nil
	})
	if found != 2 {
		t.Fatalf("facts=%d", found)
	}
	var old *ast.SelectBranch
	_ = walk.Inspect(program, func(node any) error {
		if b, ok := node.(*ast.SelectBranch); ok {
			old = b
		}
		return nil
	})
	p = parser.New(lexer.New("module main\nfn Empty() void {}\n"))
	a.Analyze(p.ParseProgram())
	if _, ok := a.SelectBranchInfoOf(old); ok {
		t.Fatal("old snapshot fact retained")
	}
}
