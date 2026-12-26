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

// MD-138 T15/T30: direct and recursive generic calls, callable substitution,
// returns/storage and finite constraints retain contracts per specialization.
// Plain callback types remain context-free and transport is not invocation.
// Rules: rules/declarations/generics.md — §28;
// rules/compiler/monomorphization.md — §8.3;
// rules/concurrency/cancellation.md — §24A(4),(7),(9).
func TestGenericExecutionRequirements(t *testing.T) {
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for _, fixture := range []string{"valid", "invalid"} {
			t.Run(fmt.Sprintf("%s/%s", depth, fixture), func(t *testing.T) {
				source, err := os.ReadFile("../../testdata/sema/generic_execution_requirements/" + fixture + "/main.sec")
				if err != nil {
					t.Fatal(err)
				}
				p := parser.New(lexer.NewWithFile(string(source), fixture+".sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithDepth(depth)
				for attempt := 0; attempt < 2; attempt++ {
					errors := a.Analyze(program)
					joined := ""
					roots := 0
					for _, item := range errors {
						joined += item.Message + "\n"
						if item.ID == diagnostics.LogicalTaskContextRequired {
							roots++
						}
					}
					if fixture == "invalid" {
						for _, want := range []string{"must return fn(T) T", "WrongContract declares require(cancellable)", "cannot use NeedsTask", "ordinary program entry is not a logical task"} {
							if !strings.Contains(joined, want) {
								t.Fatalf("missing %q:\n%s", want, joined)
							}
						}
						if roots != 4 {
							t.Fatalf("each concrete invocation must reject missing context: %d\n%s", roots, joined)
						}
						// The transported value is known to be NeedsTask, which the
						// diagnostic names.
						if count := strings.Count(joined, "because NeedsTask uses Task.Yield()"); count != 1 {
							t.Fatalf("inferred task contract produced %d diagnostics instead of one:\n%s", count, joined)
						}
						continue
					}
					if len(errors) != 0 {
						t.Fatal(joined)
					}
					counts := map[string]int{}
					for _, fn := range a.genericFuncInstances {
						if fn.InstantiationIdentity == "" {
							continue
						} // forwarded symbolic templates are not concrete instances
						want := ""
						switch fn.Name {
						case "Echo", "Recursive", "Declared", "TaskCallback", "Owned.Run", "Constrained":
							want = "require(task)"
						case "PlainCallback", "Forward", "Transport":
						default:
							continue
						}
						contract, ok := a.ExecutionContractForFunction(fn)
						if !ok {
							t.Fatalf("specialization %s has no contract (%v)", fn.Name, fn.GenericSubstitution)
						}
						actual := contract.InferredClause()
						if contract.Declared {
							actual = contract.Clause
						}
						if actual != want {
							t.Fatalf("%s %v: contract %q, want %q", fn.Name, fn.GenericSubstitution, actual, want)
						}
						counts[fn.Name]++
					}
					for _, name := range []string{"Echo", "Recursive", "Declared", "PlainCallback"} {
						if counts[name] != 2 {
							t.Fatalf("%s: %d instances, want two independent concrete contracts", name, counts[name])
						}
					}
					for _, name := range []string{"TaskCallback", "Forward", "Transport", "Owned.Run", "Constrained"} {
						if counts[name] == 0 {
							t.Fatalf("missing %s specialization", name)
						}
					}
				}
			})
		}
	}
}

// Canonical substitution must preserve contract identity without sharing its
// mutable requirement slices between the template and distinct instances.
// Nil pending summaries and explicit empty contracts must stay distinguishable.
// Rules: rules/compiler/monomorphization.md — §§4.1,8.2–8.3;
// rules/concurrency/cancellation.md — §24A(7),(9),§56(11).
func TestGenericExecutionRequirementSubstitutionIsolation(t *testing.T) {
	parameter := Type{Name: "T", Kind: GenericType}
	callback := Type{Kind: FunctionType, FunctionRequirements: []string{"task"},
		FunctionParameterTypes: []Type{parameter}, FunctionReturnType: &parameter}
	substitution := func(typ Type, kind TypeKind) Type {
		return SubstituteGenericType(typ, map[string]Type{"T": {Kind: kind, Name: string(kind)}})
	}
	t.Run("callable", func(t *testing.T) {
		first, second := substitution(callback, IntType), substitution(callback, BoolType)
		first.FunctionRequirements[0] = "thread"
		if callback.FunctionRequirements[0] != "task" || second.FunctionRequirements[0] != "task" {
			t.Fatal("callable requirement identity aliases template or other instance")
		}
		if first.FunctionParameterTypes[0].Kind != IntType || second.FunctionReturnType.Kind != BoolType {
			t.Fatal("substitution lost concrete callable signature")
		}
	})
	t.Run("argument", func(t *testing.T) {
		actual := Type{Kind: FunctionType, FunctionRequirements: []string{"task"}}
		first := SubstituteGenericType(parameter, map[string]Type{"T": actual})
		second := SubstituteGenericType(parameter, map[string]Type{"T": actual})
		first.FunctionRequirements[0] = "thread"
		if actual.FunctionRequirements[0] != "task" || second.FunctionRequirements[0] != "task" {
			t.Fatal("transported callable requirement aliases its argument")
		}
	})
	t.Run("callable-type-arguments", func(t *testing.T) {
		callback.FunctionRequirements = []string{"task"}
		carrier := callback
		carrier.TypeArgs = []Type{parameter}
		got := substitution(carrier, IntType)
		if got.FunctionParameterTypes[0].Kind != IntType || got.FunctionReturnType.Kind != IntType || got.FunctionRequirements[0] != "task" {
			t.Fatal("generic callable carrier was not substituted", got)
		}
	})
	t.Run("nested", func(t *testing.T) {
		callback.FunctionRequirements = []string{"task"}
		carrier := Type{Kind: StructType, Name: "Holder", TypeArgs: []Type{parameter}, Fields: []StructField{{Name: "Work", Type: callback}}}
		first, second := substitution(carrier, IntType), substitution(carrier, BoolType)
		first.Fields[0].Type.FunctionRequirements[0] = "thread"
		if carrier.Fields[0].Type.FunctionRequirements[0] != "task" || second.Fields[0].Type.FunctionRequirements[0] != "task" {
			t.Fatal("nested callable requirement identity aliases template or other instance")
		}
	})
	t.Run("interface", func(t *testing.T) {
		iface := Type{Kind: InterfaceType, Name: "Work", TypeArgs: []Type{parameter}, InterfaceMethods: []Function{{Name: "Run", ExecutionRequirements: []string{"task"}, ReturnType: parameter}}}
		first, second := substitution(iface, IntType), substitution(iface, BoolType)
		first.InterfaceMethods[0].ExecutionRequirements[0] = "thread"
		if iface.InterfaceMethods[0].ExecutionRequirements[0] != "task" || second.InterfaceMethods[0].ExecutionRequirements[0] != "task" {
			t.Fatal("interface requirement identity aliases template or other instance")
		}
	})
	for _, pending := range []bool{false, true} {
		t.Run(fmt.Sprintf("pending=%t", pending), func(t *testing.T) {
			typ := Type{Kind: FunctionType, FunctionParameterTypes: []Type{parameter}, FunctionRequirements: []string{}}
			if pending {
				typ.FunctionRequirements = nil
				typ.FunctionRequirementBody = "unresolved-body"
			}
			got := substitution(typ, IntType)
			if (got.FunctionRequirements == nil) != pending || got.FunctionRequirementBody != typ.FunctionRequirementBody {
				t.Fatal("substitution changed known/unknown requirement state", got)
			}
		})
	}
}

// Distinct concrete function instances own their declared contract metadata;
// changing a retained instance cannot alter the declaration or its sibling.
// Rules: rules/compiler/monomorphization.md — §§4.1,8.2–8.3;
// rules/concurrency/cancellation.md — §24A(5),(9).
func TestGenericExecutionRequirementInstanceIsolation(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/generic_execution_requirements/valid/main.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	instances := []Function{}
	for _, instance := range a.genericFuncInstances {
		if instance.Name == "Declared" && instance.InstantiationIdentity != "" {
			instances = append(instances, instance)
		}
	}
	if len(instances) != 2 {
		t.Fatal("expected two concrete instances", len(instances))
	}
	instances[0].ExecutionRequirements[0] = "thread"
	if instances[1].ExecutionRequirements[0] != "task" || a.functions["Declared"][0].ExecutionRequirements[0] != "task" {
		t.Fatal("instance requirement identity aliases template or other instance")
	}
}

// Generic parameters cannot introduce effect variables; the finite vocabulary
// applies inside generic declarations just as it does in ordinary callables.
// Rules: rules/concurrency/cancellation.md — §24A(1),(9);
// rules/declarations/generics.md — §28.
func TestGenericExecutionRequirementNoEffectVariables(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/generic_execution_requirements/effect_variable_invalid/main.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(source), "effect_variable_invalid.sec"))
	p.ParseProgram()
	if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], `unsupported require entry "E"`) {
		t.Fatal(p.Errors())
	}
}

// Transported inferred contracts are checked at the child boundary; independent
// transferability gaps must neither erase them nor make them creator requirements.
// Rules: rules/concurrency/cancellation.md §24A(9)-(10); MD-138 T31.
func TestGenericExecutionRequirementTransportSpawnBoundary(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/generic_execution_requirements/transport_spawn/main.sec")
	if err != nil {
		t.Fatal(err)
	}
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
	for _, diagnostic := range errors {
		if diagnostic.ID == diagnostics.LogicalTaskContextRequired || strings.Contains(diagnostic.Message, "child execution-contract facts") {
			t.Fatal("child contract was rejected or attributed to creator", errors)
		}
	}
	found := false
	for _, node := range analyzer.callGraph.Nodes() {
		contract := analyzer.executionContracts[node.ID]
		if node.Name == "main" {
			found = true
			if len(contract.Inferred) != 0 {
				t.Fatal("child requirements leaked to creator", contract)
			}
		}
	}
	if !found {
		t.Fatal("missing creator contract")
	}
}
