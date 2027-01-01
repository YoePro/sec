package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

const contractDomainTypes = `module main
type Low int range 0..10
type High int range 20..30
type Touch int range 10..20
type Below int range 0..<10
type Inner int range 2..5
type Odd int odd
type Even int even
type Fours int multipleOf 4
type SixPlusOne int range 1..100 odd
type Small Low even
type OddSmall Low odd
type Few int in [1, 3, 5]
type Others int in [2, 4, 200]
type Mixed int in [3, 4]
type Byte uint8 range 200..255
type Negative int range -20..-1
type Cold float64 range -50.0..0.0
type Warm float64 range 0.5..50.0
type Frozen float64 range -50.0..<0.5
type Ten decimal range 0.0..10.0
type Thirty decimal range 20.5..30.5
type Yes string in ["yes", "y"]
type No string in ["no", "n"]
type Any string in ["no", "yes"]
type Long string minLen 2
type Color enum { Red, Green, Blue }
type Warmish Color in [Color.Red]
type Coolish Color in [Color.Blue, Color.Green]
type Point struct { X: int }
type Corner Point in [Point { X: 1 }]
type Edge Point in [Point { X: 2 }]
`

// TestContractDomainRelations covers T11: subset, partial overlap, proven
// disjointness and unknown over ranges, parity, multiples, lists, inherited
// conjunctions and boundaries, and the mapping of each conversion.
// Rules: rules/analysis/pitfall_analysis.md — §§ 76(2)-(4), 76(6).
func TestContractDomainRelations(t *testing.T) {
	a, failures := analyzeSourceWithAnalyzer(t, contractDomainTypes+"fn main() int { return 0 }\n")
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	for _, test := range []struct {
		source, target string
		want           ContractDomainRelation
	}{
		{"High", "Low", ContractDomainDisjoint},
		{"Touch", "Low", ContractDomainOverlap},
		{"Touch", "Below", ContractDomainDisjoint},
		{"Inner", "Low", ContractDomainSubset},
		{"Low", "Inner", ContractDomainOverlap},
		{"Odd", "Even", ContractDomainDisjoint},
		{"Fours", "Even", ContractDomainSubset},
		{"Even", "Fours", ContractDomainOverlap},
		{"Odd", "Fours", ContractDomainDisjoint},
		{"SixPlusOne", "Odd", ContractDomainSubset},
		{"Small", "OddSmall", ContractDomainDisjoint},
		{"Small", "Low", ContractDomainSubset},
		{"int", "Low", ContractDomainOverlap},
		{"Few", "Others", ContractDomainDisjoint},
		{"Few", "Odd", ContractDomainSubset},
		{"Few", "Even", ContractDomainDisjoint},
		{"Few", "Mixed", ContractDomainOverlap},
		{"Even", "Few", ContractDomainDisjoint},
		{"High", "Few", ContractDomainDisjoint},
		{"int", "Few", ContractDomainOverlap},
		// 200 is the only value a uint8 can hold of the list.
		{"Others", "Byte", ContractDomainOverlap},
		{"High", "Byte", ContractDomainDisjoint},
		// Nothing reaches the contract: the conversion itself fails.
		{"Negative", "Byte", ContractDomainUnknown},
		{"Cold", "Warm", ContractDomainDisjoint},
		{"Frozen", "Warm", ContractDomainDisjoint},
		{"Frozen", "Cold", ContractDomainUnknown},
		{"High", "Ten", ContractDomainDisjoint},
		{"Thirty", "Ten", ContractDomainDisjoint},
		{"Touch", "Ten", ContractDomainUnknown},
		// A float source of an integer has no mapping here.
		{"Cold", "High", ContractDomainUnknown},
		{"Yes", "No", ContractDomainDisjoint},
		{"Yes", "Any", ContractDomainOverlap},
		{"No", "Long", ContractDomainOverlap},
		// A plain string may hold anything.
		{"string", "Yes", ContractDomainUnknown},
		{"Warmish", "Coolish", ContractDomainDisjoint},
		{"Corner", "Edge", ContractDomainUnknown},
		{"High", "int", ContractDomainUnknown},
	} {
		if got := a.relateContractDomains(a.types[test.source], a.types[test.target]); got != test.want {
			t.Errorf("%s -> %s = %s, want %s", test.source, test.target, got, test.want)
		}
	}
	// An undecided contract proves no acceptance, but the others still prove
	// that nothing is accepted.
	for target, want := range map[string]ContractDomainRelation{"Any": ContractDomainUnknown, "No": ContractDomainDisjoint} {
		typ := a.types[target]
		typ.Contracts = append([]Contract{RegexContract{}}, typ.Contracts...)
		if got := a.relateContractDomains(a.types["Yes"], typ); got != want {
			t.Errorf("Yes -> %s with a regex = %s, want %s", target, got, want)
		}
	}
}

// contractDomainFindings analyzes a body and returns its errors and findings of
// the rule.
// Rules: rules/analysis/pitfall_analysis.md — § 76.
func contractDomainFindings(t *testing.T, body string) ([]Error, []PitfallFinding) {
	t.Helper()
	source := contractDomainTypes
	a, failures := analyzeSourceWithAnalyzer(t, source+body)
	found := []PitfallFinding{}
	for _, finding := range a.PitfallAnalysis().Findings() {
		if finding.Rule == PitfallDisjointContractDomains {
			found = append(found, finding)
		}
	}
	return failures, found
}

// TestContractDomainFindings covers T12 and T13: only a conversion no value can
// pass is reported, handled or not, as an advisory without an edit; the program
// stays valid and keeps its run-time check.
// Rules: rules/analysis/pitfall_analysis.md — §§ 76(3), 76(5)-(6).
func TestContractDomainFindings(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       int
	}{
		{"disjoint", "fn F(x: High) Low {\n return Low(x)\n}\n", 1},
		{"handled", "fn F(x: High) int {\n let y := try Low(x) {\n Err(_) => { return 0 }\n }\n discard y\n return 1\n}\n", 1},
		{"strings", "fn F(x: Yes) No {\n return No(x)\n}\n", 1},
		{"overlap", "fn F(x: Touch) Low {\n return Low(x)\n}\n", 0},
		{"subset", "fn F(x: Inner) Low {\n return Low(x)\n}\n", 0},
		{"unknown", "fn F(x: string) Yes {\n return Yes(x)\n}\n", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			failures, found := contractDomainFindings(t, test.body)
			for _, failure := range failures {
				if failure.Severity == "" || failure.Severity == diagnostics.SeverityError {
					t.Fatal(failure)
				}
			}
			if len(found) != test.want {
				t.Fatalf("findings %+v, want %d", found, test.want)
			}
			for _, finding := range found {
				if finding.Classification != PitfallLikelyMistake || finding.Confidence != PitfallConfidenceProven || finding.DiagnosticID != "" || len(finding.Actions) != 0 || len(finding.EvidenceFor) != 3 {
					t.Errorf("%+v", finding)
				}
			}
		})
	}
}

// TestContractDomainMismatchKeepsItsError covers T12: a rejected assignment has
// its one error, explained by the two contracts when nothing satisfies both.
// Rules: rules/analysis/pitfall_analysis.md — §§ 48, 76(5).
func TestContractDomainMismatchKeepsItsError(t *testing.T) {
	for _, test := range []struct {
		name, body string
		explained  bool
	}{
		{"let", "fn F(x: High) void {\n let y: Low := x\n discard y\n}\n", true},
		{"assignment", "fn F(x: High, a: Low) void {\n let mut y := a\n y = x\n discard y\n}\n", true},
		{"overlap", "fn F(x: Touch) void {\n let y: Low := x\n discard y\n}\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			failures, found := contractDomainFindings(t, test.body)
			if len(failures) != 1 || strings.Contains(failures[0].Help, string(PitfallDisjointContractDomains)) != test.explained {
				t.Fatalf("errors %+v", failures)
			}
			if test.explained && !strings.Contains(failures[0].Help, "High admits range 20..30") {
				t.Errorf("help %q", failures[0].Help)
			}
			if len(found) != 0 && (!test.explained || found[0].Classification != PitfallProvenInvalid) {
				t.Errorf("findings %+v", found)
			}
		})
	}
}

// TestContractDomainAnalysisChangesNoCheck covers T13 and T14: without a search
// budget the rule is not evaluated, and the run-time plan of the conversion is
// the same as with it.
// Rules: rules/analysis/pitfall_analysis.md — § 76(6).
func TestContractDomainAnalysisChangesNoCheck(t *testing.T) {
	source := "module main\ntype Low int range 1000..2000\nfn F(x: int8) Low {\n return Low(x)\n}\n"
	program := parser.New(lexer.NewWithFile(source, "domains.sec")).Parse().Program
	for _, budget := range []int{0, 100000} {
		a := NewAnalyzerWithScalarPlanAndDepth(layout.ResolvedScalarPlan{PointerWidthBits: 64}, AnalysisInteractive)
		if err := a.SetPitfallBudget(budget, 1000); err != nil {
			t.Fatal(err)
		}
		a.Analyze(program)
		if len(a.resolvedNamedContractConversions) != 1 {
			t.Fatalf("%d plans", len(a.resolvedNamedContractConversions))
		}
		for _, plan := range a.resolvedNamedContractConversions {
			if len(plan.Predicates) != 1 || plan.ContractProofs[0].Class != ContractRuntimeCheck || plan.Unavailable != "" {
				t.Errorf("budget %d: %+v %+v", budget, plan.Predicates, plan.ContractProofs)
			}
		}
		for _, evaluation := range a.PitfallAnalysis().Evaluations() {
			want := PitfallStateFinding
			if budget == 0 {
				want = PitfallStateNotEvaluated
			}
			if evaluation.Rule == PitfallDisjointContractDomains && evaluation.State != want {
				t.Errorf("budget %d: state %s", budget, evaluation.State)
			}
		}
	}
}

// TestContractDomainCacheReplay covers T14: a cached body gives the same
// findings as a cold analysis.
// Rules: rules/analysis/pitfall_analysis.md — §§ 57, 76(6).
func TestContractDomainCacheReplay(t *testing.T) {
	source := "module main\ntype Low int range 0..10\ntype High int range 20..30\nfn F(x: High) Low {\n return Low(x)\n}\n"
	cache := &PitfallCache{}
	scope := PitfallCacheScope{Module: "main", CompilationPlan: "plan", CompilerModel: "model"}
	for run := range 2 {
		a := NewAnalyzerWithScalarPlanAndDepth(layout.ResolvedScalarPlan{PointerWidthBits: 64}, AnalysisInteractive)
		program, revisions := pitfallCacheFixture(t, source, a.analysisDepth)
		_, usage, err := a.AnalyzeWithPitfallCache(program, cache, scope, revisions)
		if err != nil || usage.Hits != run || usage.Misses != 1-run {
			t.Fatalf("run %d: %+v %v", run, usage, err)
		}
		if found := a.PitfallAnalysis().Findings(); len(found) != 1 || found[0].Rule != PitfallDisjointContractDomains {
			t.Errorf("run %d: %+v", run, found)
		}
	}
}
