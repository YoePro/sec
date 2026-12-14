package sema

import (
	"os"
	"reflect"
	"testing"

	"sec/internal/ast"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// Explicit duplication stays an ordinary resolved operation, not a name-based
// ownership rule. Implicit fields and method calls expose receiver demand,
// and compiler fallback materialization observes the complete value.
// Rules: rules/analysis/parameter_usage_analysis.md — §§34–38,83;
// rules/memory/copy_move.md — §3.3, §22.
func TestParameterUsageCompleteOperations(t *testing.T) {
	const file = "../../testdata/sema/parameter_usage_complete_operations.sec"
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		p := parser.New(lexer.NewWithFile(string(source), file))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzerWithDepth(depth)
		if errors := a.Analyze(program); len(errors) != 0 {
			t.Fatal(errors)
		}
		selectedUserCalls := 0
		for call, selected := range a.resolvedCalls {
			if selected.Function.Name != "Custom.ToString" {
				continue
			}
			selectedUserCalls++
			member := call.Callee.(*ast.MemberExpression)
			if fact, known := a.CompilerKnownMemberAt(member.Property.Token.File, member.Property.Token.Line, member.Property.Token.Column); known && fact.Category == CompilerProvidedFallbackMember {
				t.Fatalf("selected user method retained fallback identity: %+v", fact)
			}
		}
		if selectedUserCalls != 1 {
			t.Fatalf("selected user calls = %d", selectedUserCalls)
		}

		analysis := a.ParameterUsageAnalysis()
		get := func(name string) ParameterUsageCallableSummary { return parameterUsageSummaryNamed(t, analysis, name) }
		for _, name := range []string{"Clone", "Read", "ExplicitRead"} {
			r := get(name).Receiver
			if r == nil || r.Demand.Access != ParameterAccessRead || r.Demand.Mutation != ParameterNoMutation || !hasParameterUsePlace(r.Uses, "self.Values[0]") || hasParameterShape(r.Demand.Shapes, ParameterShapeWholeValue) {
				t.Fatalf("%s: %+v", name, r)
			}
		}
		if !reflect.DeepEqual(get("Clone").Receiver.Demand, get("ExplicitRead").Receiver.Demand) {
			t.Fatal("implicit field differs from explicit field")
		}
		twice := get("Twice").Receiver
		if len(twice.Uses) != 2 || twice.Uses[0].Place.RootID != twice.Uses[1].Place.RootID || twice.Declaration.Line == 0 {
			t.Fatal("implicit receiver projections lack one declaration-owned root", twice)
		}
		for _, name := range []string{"Set", "SetForward"} {
			r := get(name).Receiver
			if r == nil || r.Demand.Mutation != ParameterElementOrFieldMutation || !hasParameterUsePlace(r.Uses, "self.Values[0]") {
				t.Fatalf("%s: %+v", name, r)
			}
		}
		for _, name := range []string{"CloneNamed", "ReadForward"} {
			v := get(name).Parameters[0]
			if v.Demand.Ownership != ParameterBorrowSufficient || !hasParameterUsePlace(v.Uses, "frame.Values[0]") {
				t.Fatal(name, v)
			}
		}
		copy := get("ReadCopy").Parameters[0]
		if copy.Demand.Ownership != ParameterBorrowSufficient {
			t.Fatal("incidental local copy forced ownership", copy)
		}
		owned := get("CopyOut").Parameters[0]
		if owned.Demand.Ownership != ParameterOwnershipRequired {
			t.Fatal("returned copy lost owned-value demand", owned)
		}
		whole := get("Whole").Parameters[0]
		if !hasParameterShape(whole.Demand.Shapes, ParameterShapeWholeValue) || whole.Demand.Ownership != ParameterBorrowSufficient {
			t.Fatal("fallback materialization lost demand", whole)
		}
		if hasParameterShape(get("UserText").Parameters[0].Demand.Shapes, ParameterShapeWholeValue) {
			t.Fatalf("user ToString inherited compiler fallback demand: caller=%+v callee=%+v", get("UserText").Parameters[0].Demand, get("ToString").Receiver.Demand)
		}
		for _, p := range get("Equal").Parameters {
			if !hasParameterShape(p.Demand.Shapes, ParameterShapeWholeValue) || p.Demand.Ownership != ParameterBorrowSufficient {
				t.Fatal("whole-referent equality lost demand", p)
			}
		}
		if hasParameterShape(get("Projected").Parameters[0].Demand.Shapes, ParameterShapeWholeValue) {
			t.Fatal("projected dereference became a whole-value demand")
		}
	}
}

// Retention comes from the canonical escape summary and joins monotonically;
// observation order cannot hide unknown/foreign/cross-thread lifetime demand.
// Rules: rules/analysis/parameter_usage_analysis.md — §§34,38,53.
func TestParameterUsageRetentionJoin(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzerRaw(t, storageDomainDeclarations+"fn Keep(value: ref int) void {\n slot = value\n}\n")
	if len(errors) == 0 {
		t.Fatal("expected invalid short-lived store")
	}
	value := parameterUsageSummaryNamed(t, a.ParameterUsageAnalysis(), "Keep").Parameters[0]
	if value.Demand.Lifetime != ParameterLifetimeRetained {
		t.Fatal(value)
	}
	b := parameterUsageBuilder{}
	for _, dispositions := range [][]EscapeParameterDisposition{
		{EscapeParameterUnknownRetention, EscapeParameterRetained, EscapeParameterReturned},
		{EscapeParameterReturned, EscapeParameterRetained, EscapeParameterUnknownRetention},
	} {
		p := ParameterUsageParameterSummary{DeclaredType: Type{Kind: ReferenceType}, Demand: defaultParameterDemand()}
		b.applyEscapeDispositions(&p, dispositions)
		if p.Demand.Lifetime != ParameterLifetimeUnknown {
			t.Fatal(p.Demand)
		}
	}
}
