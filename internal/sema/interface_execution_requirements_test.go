package sema

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// MD-138 T28–T30: weaker implementations conform; normalized requirements survive
// inherited and substituted interface contracts, open dispatch and constraints.
// Transport alone adds no invocation requirements. Mandatory checks run at every
// analysis depth, including reuse of one Analyzer across snapshots.
// Rules: rules/declarations/interfaces.md — §§5–6,9;
// rules/concurrency/cancellation.md — §24A(7),(9).
func TestInterfaceExecutionRequirements(t *testing.T) {
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		t.Run(fmt.Sprint(depth), func(t *testing.T) {
			for _, fixture := range []string{"valid", "invalid", "inheritance_invalid"} {
				analyzer := NewAnalyzerWithDepth(depth)
				source, err := os.ReadFile("../../testdata/sema/interface_execution_requirements/" + fixture + "/main.sec")
				if err != nil {
					t.Fatal(err)
				}
				p := parser.New(lexer.NewWithFile(string(source), fixture+".sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				for attempt := 0; attempt < 2; attempt++ {
					errors := analyzer.Analyze(program)
					joined := ""
					for _, diagnostic := range errors {
						joined += diagnostic.Message + "\n"
					}
					switch fixture {
					case "valid":
						if len(errors) != 0 {
							t.Fatal(joined)
						}
						combined := analyzer.types["Combined"]
						if len(combined.InterfaceMethods) != 1 || strings.Join(combined.InterfaceMethods[0].ExecutionRequirements, ",") != "task" {
							t.Fatal("normalized inherited requirements lost", combined.InterfaceMethods)
						}
						for _, name := range []string{"ThroughInterface", "ThroughConstraint", "ThroughGenericInterface", "ThroughGenericConstraint", "ThroughStaticInterface"} {
							fn := analyzer.functions[name][0]
							contract, ok := analyzer.ExecutionContractOf(callableID(fn))
							if !ok || contract.InferredClause() != "require(task)" {
								t.Fatalf("%s: %+v, %v", name, contract, ok)
							}
						}
						contract, ok := analyzer.ExecutionContractOf(callableID(analyzer.functions["Transport"][0]))
						if !ok || len(contract.Inferred) != 0 {
							t.Fatal("transport acquired execution requirements", contract)
						}
						for _, fact := range analyzer.interfaceConformanceFacts {
							if fact.State != diagnostics.ProofValid {
								t.Fatal("valid conformance not proven", fact)
							}
						}
					case "invalid":
						for _, want := range []string{"type Inferred method Work has require(task)", "type Declared method Work does not match interface PlainWork", "type NeedsBoth method Work does not match interface TaskWork", "Fixed declares require(cancellable)", "ordinary program entry is not a logical task"} {
							if !strings.Contains(joined, want) {
								t.Fatalf("missing %q:\n%s", want, joined)
							}
						}
						rootErrors := 0
						for _, diagnostic := range errors {
							if diagnostic.ID == diagnostics.LogicalTaskContextRequired && strings.Contains(diagnostic.Message, "ordinary program entry") {
								rootErrors++
							}
						}
						if rootErrors != 2 {
							t.Fatalf("interface and concrete constraint calls must both require a task: %d\n%s", rootErrors, joined)
						}
						invalid := 0
						for _, fact := range analyzer.interfaceConformanceFacts {
							if fact.State == diagnostics.ProofInvalid {
								invalid++
							}
						}
						if invalid != 3 {
							t.Fatalf("invalid conformance facts: %d", invalid)
						}
					case "inheritance_invalid":
						for _, want := range []string{"inherited interface method Work conflicts in Mixed", "inherited interface method Work conflicts in Distinct", "incompatible callable contract in OwnConflict"} {
							if !strings.Contains(joined, want) {
								t.Fatalf("missing %q:\n%s", want, joined)
							}
						}
					}
				}
			}
		})
	}
}

// Changing only an interface clause invalidates conformance and invocation
// proofs; restoring it on the same Analyzer must recover without stale facts.
// Rules: rules/concurrency/cancellation.md — §24A(9),§56(11).
func TestInterfaceExecutionRequirementEdits(t *testing.T) {
	const source = `module main
interface Work { fn Run() void require(task) }
type Worker struct {}
impl Worker implements Work { fn Run() void { Task.Yield() } }
fn Invoke(value: ref Work) void { value.Run() }
`
	a := NewAnalyzer()
	for _, clause := range []string{"require(task)", "", "require(task)"} {
		text := strings.Replace(source, "require(task)", clause, 1)
		p := parser.New(lexer.NewWithFile(text, "edit.sec"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		errors := a.Analyze(program)
		if clause == "" {
			if len(errors) != 1 || errors[0].ID != diagnostics.InterfaceMemberIncompatible {
				t.Fatal(errors)
			}
		} else if len(errors) != 0 {
			t.Fatal(errors)
		}
		if len(a.interfaceConformanceFacts) != 1 {
			t.Fatal(a.interfaceConformanceFacts)
		}
		invalid := a.interfaceConformanceFacts[0].State == diagnostics.ProofInvalid
		if invalid != (clause == "") {
			t.Fatal("stale conformance", a.interfaceConformanceFacts)
		}
		contract, ok := a.ExecutionContractOf(callableID(a.functions["Invoke"][0]))
		if clause != "" && (!ok || contract.InferredClause() != "require(task)") {
			t.Fatal("stale invocation requirement", contract)
		}
		if entries := a.types["Work"].InterfaceMethods[0].ExecutionRequirements; (len(entries) != 0) != (clause != "") {
			t.Fatal("stale interface clause", entries)
		}
	}
}

// A missing post-inference implementation summary cannot prove a context-free
// implementation, even when the structural method signature is compatible.
// Rules: rules/concurrency/cancellation.md — §24A(4),(7),(9),§56(11).
func TestInterfaceExecutionRequirementMissingSummary(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/interface_execution_requirements/valid/main.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	method := a.functions["Plain.Work"][0]
	required := a.types["Combined"].InterfaceMethods[0]
	if !a.interfaceExecutionRequirementsCompatible(method, required) {
		t.Fatal("resolved empty implementation summary rejected")
	}
	delete(a.executionContracts, callableID(method))
	if a.interfaceExecutionRequirementsCompatible(method, required) {
		t.Fatal("missing summary treated as proven empty")
	}
}
