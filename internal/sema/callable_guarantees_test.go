package sema

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestDeclaredCallableGuaranteeNormalization covers concrete, abstract and
// foreign declaration roles without turning pending claims into proof.
// Rules: rules/foundations/attributes.md — §§96-98; MD-045 T13,T69.
func TestDeclaredCallableGuaranteeNormalization(t *testing.T) {
	const annotations = "@stackBound(bytes: 0, measurement: \"semantic\")\n@stackBound(bytes: 1 << 100)\n@noReentry\n"
	for _, tc := range []struct {
		name, source string
		class        CallableGuaranteeClassification
	}{
		{"function", annotations + "fn F(value: int) int { return value }", CallableGuaranteeObligation},
		{"method", "type S struct {}\nimpl S { " + annotations + "fn F(value: int) int { return value } }", CallableGuaranteeObligation},
		{"interface", "interface I { " + annotations + "fn F() void }", CallableGuaranteeRequirement},
		{"function_type", annotations + "type C fn() void require(task)", CallableGuaranteeRequirement},
		{"foreign", annotations + "extern \"C\" fn F() void", CallableGuaranteeUntrusted},
		{"unsafe", annotations + "unsafe fn F() void {}", CallableGuaranteeObligation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, errors := analyzeSourceWithAnalyzerRaw(t, "module main\n"+tc.source+"\n")
			// A foreign claim is legal on its own; only a proof needs a contract
			// that attests to it (ffi.md § 57.1).
			if (len(errors) == 0) != (tc.name == "foreign") {
				t.Fatal("unexpected acceptance of unproved guarantees", errors)
			}
			for _, issue := range errors {
				if issue.ID != diagnostics.CompilerCapabilityUnavailable {
					t.Fatal(errors)
				}
			}
			var contract *OpenCallableContract
			switch tc.name {
			case "method":
				contract = CallableContractOf(a.functions["S.F"][0])
			case "interface":
				contract = interfaceInvocationContract(a.types["I"], a.types["I"].InterfaceMethods[0])
			case "function_type":
				contract = functionTypeGraphContract(a.types["C"])
				if !reflect.DeepEqual(contract.ExecutionRequirements, []string{"task"}) {
					t.Fatal(contract)
				}
			default:
				contract = CallableContractOf(a.functions["F"][0])
			}
			g := contract.Guarantees
			if !g.Machine.Present || g.Machine.Bytes != "1267650600228229401496703205376" || !g.Semantic.Present || g.Semantic.Bytes != "0" || !g.NoReentry || g.Classification != tc.class || g.Declaration.Line == 0 || !g.valid(CallGraphScope{}) {
				t.Fatalf("lost normalized claim: %+v", g)
			}
			if contract.ID == "" || !validGraphCallableContract(contract, CallGraphScope{}) {
				t.Fatal(contract)
			}
			if tc.name == "foreign" && contract.ABI != "C" || tc.name == "unsafe" && !contract.Unsafe || tc.name == "method" && contract.Receiver == "" {
				t.Fatal("normalization erased ABI/safety/receiver", contract)
			}
			encoded, err := json.Marshal(contract)
			if err != nil || !strings.Contains(string(encoded), "1267650600228229401496703205376") || !strings.Contains(string(encoded), string(tc.class)) {
				t.Fatal("transport lost claims/provenance", string(encoded), err)
			}
			var roundTrip OpenCallableContract
			if err := json.Unmarshal(encoded, &roundTrip); err != nil || !reflect.DeepEqual(roundTrip.Guarantees, g) || !validGraphCallableContract(&roundTrip, CallGraphScope{}) {
				t.Fatal("transport lost canonical identity", roundTrip, err)
			}
		})
	}
}

// TestDeclaredCallableGuaranteeValidation keeps malformed or stale declaration
// metadata from passing graph validation or surviving an analyzer reset.
// Rules: rules/foundations/attributes.md — §98(2-3); call_graph.md §47(5).
func TestDeclaredCallableGuaranteeValidation(t *testing.T) {
	a, _ := analyzeSourceWithAnalyzerRaw(t, "module main\n@noReentry\nfn F() void {}\n")
	contract := CallableContractOf(a.functions["F"][0])
	if contract.Guarantees.Machine.Present || contract.Guarantees.Semantic.Present || !contract.Guarantees.NoReentry {
		t.Fatal("noReentry fabricated a stack bound", contract)
	}
	for _, mutate := range []func(*OpenCallableContract){
		func(c *OpenCallableContract) { c.Guarantees.Classification = "verified" },
		func(c *OpenCallableContract) { c.Guarantees.CompilationPlan = "other" },
		func(c *OpenCallableContract) {
			c.Guarantees.Machine = DeclaredStackGuarantee{Present: true, Bytes: "-1", Source: c.Guarantees.NoReentrySource}
		},
		func(c *OpenCallableContract) {
			c.Guarantees.Machine = DeclaredStackGuarantee{Present: true, Bytes: "01", Source: c.Guarantees.NoReentrySource}
		},
	} {
		bad := cloneOpenCallableContract(contract)
		mutate(bad)
		bad.setIdentity()
		if validGraphCallableContract(bad, CallGraphScope{}) {
			t.Fatal("invalid declaration claim accepted", bad)
		}
	}
	p := parser.New(lexer.New("module main\n\nfn F() void {}\n"))
	if errors := a.Analyze(p.ParseProgram()); len(errors) != 0 {
		t.Fatal(errors)
	}
	if !a.functions["F"][0].CallableGuarantees.empty() {
		t.Fatal("stale claims survived analysis reset")
	}
	for _, input := range []string{"@stackBound(bytes: -1)", "@stackBound(bytes: 1)\n@stackBound(bytes: 2)"} {
		b, _ := analyzeSourceWithAnalyzerRaw(t, "module main\n"+input+"\nfn F() void {}\n")
		if !b.functions["F"][0].CallableGuarantees.empty() {
			t.Fatal("invalid source published claims")
		}
	}
}

// TestDeclaredCallableGuaranteeIdentity keeps order/source edits out of contract
// identity, bounds out of overload identity, and independent requirements intact.
// Rules: rules/foundations/attributes.md — §96(6); MD-045 T14,T69.
func TestDeclaredCallableGuaranteeIdentity(t *testing.T) {
	first := "@stackBound(bytes: 64)\n@stackBound(bytes: 0, measurement: \"semantic\")\n@noReentry\n"
	second := "\n// moved attributes\n@noReentry\n@stackBound(measurement: \"semantic\", bytes: 0)\n@stackBound(bytes: 8 * 8, measurement: \"machine\")\n"
	a, _ := analyzeSourceWithAnalyzerRaw(t, "module main\n"+first+"fn F() void {}")
	b, _ := analyzeSourceWithAnalyzerRaw(t, "module main\n"+second+"fn F() void {}")
	x, y := CallableContractOf(a.functions["F"][0]), CallableContractOf(b.functions["F"][0])
	if x.ID != y.ID || x.Guarantees.Machine.Source.Line == y.Guarantees.Machine.Source.Line {
		t.Fatal("order/source affected identity", x, y)
	}
	changed := a.functions["F"][0]
	changed.CallableGuarantees.Machine.Bytes = "65"
	if callableID(changed) != callableID(a.functions["F"][0]) || CallableContractOf(changed).ID == x.ID {
		t.Fatal("guarantee confused declaration and invocation identity")
	}
	if !sameConcreteType(functionTypeFromFunction(changed), functionTypeFromFunction(a.functions["F"][0])) {
		t.Fatal("guarantee became a nominal type discriminator")
	}
	copy := cloneOpenCallableContract(x)
	copy.Guarantees.Machine.Bytes = "999"
	if CallableContractOf(a.functions["F"][0]).Guarantees.Machine.Bytes != "64" {
		t.Fatal("mutable snapshot escaped")
	}
}

// TestDeclaredCallableGuaranteeSpecialization preserves claims through generic
// substitution and post-Sema type snapshots without sharing mutable storage.
// Rules: rules/compiler/monomorphization.md — §§4,8; MD-045 T13,T14.
func TestDeclaredCallableGuaranteeSpecialization(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzerRaw(t, `module main
@stackBound(bytes: 0)
@noReentry
fn F[T](value: T) T { return value }
fn Use() int { return F[int](1) }
@stackBound(bytes: 32)
type C[T] fn(T) T
fn UseC(callback: C[int]) void { discard callback }
`)
	for _, issue := range errors {
		if issue.ID != diagnostics.CompilerCapabilityUnavailable {
			t.Fatal(errors)
		}
	}
	if len(a.genericFuncInstances) == 0 {
		t.Fatal("no concrete specialization")
	}
	found := false
	for _, function := range a.genericFuncInstances {
		if function.Name != "F" {
			continue
		}
		found = true
		contract := CallableContractOf(function)
		if function.InstantiationIdentity == "" || !contract.Guarantees.Machine.Present || contract.Guarantees.Machine.Bytes != "0" || !contract.Guarantees.NoReentry {
			t.Fatal("specialization lost claims", function)
		}
	}
	if !found {
		t.Fatal("generic instance under test was not found", a.genericFuncInstances)
	}
	template := a.types["C"]
	concrete := SubstituteGenericType(template, map[string]Type{"T": a.types["int"]})
	actual := a.functions["UseC"][0].Parameters[0].Type
	for _, snapshot := range []Type{actual, concrete, semanticSnapshotType(concrete), enumConversionTypeSnapshot(concrete)} {
		contract := functionTypeGraphContract(snapshot)
		if contract == nil || contract.Guarantees.Machine.Bytes != "32" {
			t.Fatal("snapshot erased guarantee", snapshot)
		}
	}
}

// TestDeclaredCallableGuaranteePlanAndProofBoundary qualifies the existing
// canonical open contract while keeping source annotations out of proof stores.
// Rules: rules/analysis/call_graph.md — §47(5); attributes.md §98(2-3).
func TestDeclaredCallableGuaranteePlanAndProofBoundary(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzerRaw(t, `module main
@stackBound(bytes: 64)
@noReentry
type C fn() void
fn Invoke(callback: C) void { callback() }
`)
	for _, issue := range errors {
		if issue.ID != diagnostics.CompilerCapabilityUnavailable {
			t.Fatal(errors)
		}
	}
	g := a.CallGraph()
	var site CallSite
	for _, s := range g.sites {
		if s.TargetSet.Contract != nil {
			site = s
			break
		}
	}
	if site.TargetSet.Contract == nil || site.TargetSet.Contract.Guarantees.Machine.Bytes != "64" {
		t.Fatal("open invocation erased claims", g.sites)
	}
	var proofs StackCallableContractStore
	if _, usable := usableOpenStackContract(site, &proofs, StackMeasurementMachine, "plan"); usable {
		t.Fatal("annotation became verified proof")
	}
	for _, plan := range []string{"plan-a", "plan-b"} {
		scope := CallGraphScope{Module: "main", CompilationPlan: plan, CompilerModel: "test-model"}
		bound, err := g.ForCompilationPlan(scope)
		if err != nil {
			t.Fatal(err)
		}
		caller, _ := bound.CallableInScope(site.Caller)
		contract := bound.Outgoing(caller)[0].TargetSet.Contract
		if contract.Guarantees.CompilationPlan != plan || !validGraphCallableContract(contract, scope) || contract.ID == site.TargetSet.Contract.ID {
			t.Fatal("lost plan provenance", contract)
		}
		bad := cloneOpenCallableContract(contract)
		bad.Guarantees.CompilationPlan = "another-plan"
		if validGraphCallableContract(bad, scope) {
			t.Fatal("accepted foreign plan claim")
		}
	}
	if site.TargetSet.Contract.Guarantees.CompilationPlan != "" {
		t.Fatal("qualification mutated source graph")
	}
}
