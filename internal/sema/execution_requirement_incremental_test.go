package sema

import (
	"encoding/json"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// MD-138 T42: exported invocation contracts and cache compatibility distinguish
// requirement changes, including unresolved inference versus proven empty.
// Rules: rules/concurrency/cancellation.md — §56(11), §24A(7)–(9).
func TestExecutionRequirementContractIdentity(t *testing.T) {
	result := builtinType("void")
	base := Type{Kind: FunctionType, FunctionReturnType: &result, FunctionRequirements: []string{}}
	plain := functionTypeGraphContract(base)
	base.FunctionRequirements = nil
	if functionTypeGraphContract(base).ID != plain.ID {
		t.Fatal("fixed empty contract depends on slice allocation")
	}
	base.FunctionRequirements = []string{}
	for _, entries := range [][]string{{"task"}, {"thread"}, {"cancellable"}, {"task", "thread"}} {
		typ := base
		typ.FunctionRequirements = entries
		contract := functionTypeGraphContract(typ)
		if contract.ID == plain.ID {
			t.Fatalf("%v erased from exported invocation identity", entries)
		}
		copy := cloneOpenCallableContract(contract)
		copy.ExecutionRequirements[0] = "changed"
		if contract.ExecutionRequirements[0] != entries[0] {
			t.Fatal("snapshot aliases its invocation contract")
		}
	}
	base.FunctionRequirements = nil
	base.FunctionRequirementBody = "pending-body"
	if functionTypeGraphContract(base).ID == plain.ID {
		t.Fatal("unresolved summary reused an empty contract")
	}
	owner := Type{Name: "Work", Kind: InterfaceType}
	method := Function{Name: "Run", ReturnType: result, ExecutionRequirements: []string{}}
	before := interfaceInvocationContract(owner, method)
	method.ExecutionRequirements = []string{"task"}
	if interfaceInvocationContract(owner, method).ID == before.ID {
		t.Fatal("changed exported interface contract reused its identity")
	}
	for _, entries := range [][]string{{"allocator"}, {"task", "task"}, {"task", "cancellable"}} {
		invalid := cloneOpenCallableContract(before)
		invalid.ExecutionRequirements = entries
		invalid.setIdentity() // Even correctly checksummed malformed contracts fail.
		if validGraphCallableContract(invalid, CallGraphScope{}) {
			t.Fatal("invalid contract accepted", entries)
		}
	}
	var index WorkspaceCallGraphIndex
	data, err := index.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	var envelope graphCheckpoint
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	envelope.Version = 7 // Leave the otherwise valid payload and digest intact.
	old, _ := json.Marshal(envelope)
	if _, err := RestoreWorkspaceCallGraphIndex(old, nil); err == nil {
		t.Fatal("pre-requirement checkpoint accepted")
	}
}

// Reusing an Analyzer across edits never reuses a callee's previous summary,
// callable compatibility proof or generic instance. Attributes remain separate.
// Rules: rules/concurrency/cancellation.md — §56(11); MD-138 T42, T44.
func TestExecutionRequirementEditReanalysis(t *testing.T) {
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		a := NewAnalyzerWithDepth(depth)
		for _, body := range []string{"", "Task.Yield()", "", "cancel", ""} {
			source := "module main\nfn Work() void {\n" + body + "\n}\nfn Carry[T](v: T) T { return v }\nfn main() void {\n let f: fn() void := Work\n let g := Carry(Work)\n g()\n f()\n}\n"
			p := parser.New(lexer.NewWithFile(source, "edit.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			errors := a.Analyze(program)
			if (len(errors) == 0) != (body == "") {
				t.Fatalf("%s body %q: %v", depth, body, errors)
			}
		}
	}
}
