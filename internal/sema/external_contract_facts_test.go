package sema

import (
	"math/big"
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/platform/analysiscontracts"
	"sec/internal/platform/cbindings"
)

const attestedDeclaration = "@stackBound(bytes: 700, measurement: \"semantic\")\n@noReentry\n"

// foreignFact selects the fact of one declaration from a package that attests
// to exactly that declaration.
func foreignFact(t *testing.T, function Function, compiler bool) analysiscontracts.Fact {
	t.Helper()
	subject, ok := ForeignContractSubject(function, "libcrypto")
	if !ok {
		t.Fatal("no contract subject")
	}
	id, fingerprint := subject.Identity("vendor.crypto")
	versions, _ := cbindings.ParseConstraint("=3.0", false)
	pkg := &analysiscontracts.Package{ID: "vendor.crypto", Version: cbindings.Version{Major: 1}, Records: []analysiscontracts.Record{{
		Kind: analysiscontracts.Foreign, ID: id, Library: "libcrypto", LibraryVersions: versions, OS: "linux", Arch: "amd64", ABI: "gnu",
		ContractFingerprint: fingerprint, Provenance: "report"}}}
	fact, refusal := analysiscontracts.Select(analysiscontracts.Request{Plan: "plan", OS: "linux", Arch: "amd64", ABI: "gnu", Subject: subject,
		Implementation: analysiscontracts.Implementation{Library: "libcrypto", Identity: "build", Linkage: analysiscontracts.Static, Version: &cbindings.Version{Major: 3}}},
		[]analysiscontracts.Source{{Package: pkg, Authorized: true, Compiler: compiler}})
	if refusal != analysiscontracts.NoRefusal {
		t.Fatal(refusal)
	}
	return fact
}

// Rules: rules/platform/ffi.md — §§ 42, 57.1; MD-045 T38, T39, T68.
func TestForeignDeclarationStatesUnattestedClaims(t *testing.T) {
	for _, prefix := range []string{"", "unsafe "} {
		analyzer, errs := analyzeSourceWithAnalyzerRaw(t, "module main\n"+attestedDeclaration+prefix+"extern \"C\" fn Process() void\n")
		assertSemaErrors(t, errs, nil)
		function := analyzer.functions["Process"][0]
		if function.CallableGuarantees.Classification != CallableGuaranteeUntrusted || function.Unsafe != (prefix != "") {
			t.Errorf("%q: %+v", prefix, function.CallableGuarantees)
		}
	}
	// A claim about the stack is no promise about panics.
	_, errs := analyzeSourceWithAnalyzerRaw(t, "module main\n"+attestedDeclaration+"extern \"C\" fn Process(callback: c::fn() void) void\n\n@noPanic\nfn Caller(callback: c::fn() void) void {\n    Process(callback)\n}\n")
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "panic") {
		t.Errorf("errors = %v", errs)
	}
	_, errs = analyzeSourceWithAnalyzerRaw(t, "module main\n@noReentry\nfn Own() void { }\n")
	if len(errs) != 1 || errs[0].ID != diagnostics.CompilerCapabilityUnavailable {
		t.Errorf("a Sec function has an obligation, not a claim: %v", errs)
	}
}

// Rules: rules/platform/ffi.md — § 57.6; MD-045 T43.
func TestForeignContractIdentity(t *testing.T) {
	subject := func(source, library string) (string, string) {
		t.Helper()
		analyzer, errs := analyzeSourceWithAnalyzerRaw(t, "module main\n"+source+"\n")
		assertSemaErrors(t, errs, nil)
		result, ok := ForeignContractSubject(analyzer.functions["Process"][0], library)
		if !ok {
			t.Fatal("no subject for", source)
		}
		return result.Identity("vendor.crypto")
	}
	const base = attestedDeclaration + "extern \"C\" fn Process(value: int32) void"
	id, fingerprint := subject(base, "libcrypto")
	if movedID, moved := subject("\n\n"+base, "libcrypto"); movedID != id || moved != fingerprint {
		t.Error("a source position changed the identity")
	}
	for name, source := range map[string]string{
		"signature": strings.Replace(base, "int32", "int64", 1),
		"result":    strings.Replace(base, "void", "int32", 1),
		"ABI":       strings.Replace(base, "\"C\"", "\"system\"", 1),
		"symbol":    "@link_name(\"process_v2\")\n" + base,
		"variadic":  strings.Replace(strings.Replace(base, "int32)", "int32, ...)", 1), "extern", "unsafe extern", 1),
	} {
		if other, _ := subject(source, "libcrypto"); other == id {
			t.Errorf("%s kept the contract identity", name)
		}
	}
	if other, _ := subject(base, "libssl"); other == id {
		t.Error("another library kept the contract identity")
	}
	for name, source := range map[string]string{
		"bound":  strings.Replace(base, "700", "701", 1),
		"unsafe": strings.Replace(base, "extern", "unsafe extern", 1),
		"effect": "@noPanic\n" + base,
	} {
		if otherID, other := subject(source, "libcrypto"); otherID != id || other == fingerprint {
			t.Errorf("%s: identity %t, fingerprint kept %t", name, otherID == id, other == fingerprint)
		}
	}
}

// A trusted fact below several verified callers stays visible in each of them,
// through storage as well, and a changed package makes the result stale.
// Rules: rules/platform/ffi.md — §§ 57.3, 57.6; MD-045 T70.
func TestForeignTrustReachesEveryCaller(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, `module main
`+attestedDeclaration+`extern "C" fn Process() void

fn Inner() void {
    Process()
}

fn Outer() void {
    Inner()
}

fn Alone() void {
}
`)
	assertSemaErrors(t, errs, nil)
	fact := foreignFact(t, analyzer.functions["Process"][0], false)
	graph := analyzer.CallGraph()
	names, target := map[CallableID]string{}, CallableID("")
	var frames StackSummaryStore
	for _, node := range graph.Nodes() {
		names[node.ID] = node.Name
		if node.Extern {
			target = node.ID
			continue
		}
		own, _ := NewExactStackBound(big.NewInt(100))
		if err := frames.RecordSemantic(SemanticStackSummary{Callable: node.ID, CompilationPlanID: "plan", OwnFrame: own}); err != nil {
			t.Fatal(err)
		}
	}
	var contracts StackExternalContractStore
	if err := contracts.PublishForeignContracts(graph, map[CallableID]analysiscontracts.Fact{target: fact}); err != nil {
		t.Fatal(err)
	}
	var store StackSummaryStore
	checked := 0
	for _, summary := range ComposeSemanticStackSummariesWithBoundaryContracts(graph, &frames, "plan", StackBoundaryContracts{External: &contracts}) {
		want := map[string]int64{"Inner": 800, "Outer": 900, "Alone": 100}[names[summary.Callable]]
		if want == 0 {
			continue
		}
		checked++
		bytes, finite := summary.TransitiveMaximum.Bytes()
		origins := []analysiscontracts.Origin{analysiscontracts.Verified}
		if want != 100 {
			origins = append(origins, analysiscontracts.ExternalTrusted)
		}
		if !finite || bytes.Int64() != want || !reflect.DeepEqual(summary.Evidence.Origins(), origins) {
			t.Errorf("%s = %v %v", names[summary.Callable], summary.TransitiveMaximum, summary.Evidence.Origins())
		}
		if want == 900 {
			if detail := summary.MaximumCause[len(summary.MaximumCause)-1].Detail; !strings.Contains(detail, "ExternalTrusted (vendor.crypto 1.0.0)") {
				t.Errorf("cause = %q", detail)
			}
			if stale := summary.Evidence.StaleTrust([]analysiscontracts.Fact{fact}); len(stale) != 0 {
				t.Errorf("current fact is stale: %v", stale)
			}
			changed := fact
			changed.PackageFingerprint = "sha256:other"
			if stale := summary.Evidence.StaleTrust([]analysiscontracts.Fact{changed}); len(stale) != 1 || stale[0].Package != "vendor.crypto" {
				t.Errorf("stale = %v", stale)
			}
			_ = store.RecordSemantic(summary)
			scope := StackSummaryScope{summary.Callable, StackMeasurementSemantic, "plan"}
			current := map[StackSummaryScope]StackSummaryDependencies{scope: {Signature: "s", Specialization: "none", CompilerModel: "m", Fingerprint: "f"}}
			data, err := store.MarshalStackSummaries(current)
			if err != nil {
				t.Fatal(err)
			}
			var loaded StackSummaryStore
			if err := loaded.LoadStackSummaries(data, current); err != nil {
				t.Fatal(err)
			}
			if got := loaded.SemanticSummaries(); len(got) != 1 || !reflect.DeepEqual(got[0].Evidence.Trust, summary.Evidence.Trust) {
				t.Errorf("stored trust = %+v", got)
			}
		}
	}
	if checked != 3 {
		t.Fatalf("checked %d callers", checked)
	}
	fact.Origin = analysiscontracts.Verified
	if contracts.PublishForeignContracts(graph, map[CallableID]analysiscontracts.Fact{target: fact}) == nil {
		t.Error("a foreign contract was published as verified")
	}
	if origin := foreignFact(t, analyzer.functions["Process"][0], true).Origin; origin != analysiscontracts.CompilerTrusted {
		t.Errorf("compiler definition = %q", origin)
	}
}
