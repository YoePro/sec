package sema

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

const layoutQuerySource = `module main

type Pair struct {
    a: uint8,
    b: uint,
}

fn main() int {
    let s: uint := Pair.SizeOf
    let t: uint := string.SizeOf
    if s + t == 0 {
        return 1
    }
    return 0
}
`

func analyzeLayoutQuerySource(t *testing.T, a *Analyzer) {
	t.Helper()
	p := parser.New(lexer.NewWithFile(layoutQuerySource, "layout_query.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
}

// Static `T.SizeOf` queries publish the plan's exact canonical answer, the
// same value ResolvedTypeSizeOf (and so the Semantic IR fold) uses, and stay
// unresolved without a plan instead of guessing host widths.
// Rules: rules/compiler/compiler_known_members.md — § 15(4); rules/memory/layout.md — §§ 7, 33-35.
func TestLayoutQueryFactsFollowThePlan(t *testing.T) {
	for _, tc := range []struct {
		arch, pair, str, shape string
	}{{"amd64", "16", "16", "alignment 8, stride 16; fields a@0, b@8"}, {"armv7", "8", "8", "alignment 4, stride 8; fields a@0, b@4"}} {
		t.Run(tc.arch, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: tc.arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			a := NewAnalyzerWithScalarPlan(plan)
			analyzeLayoutQuerySource(t, a)
			facts := a.LayoutQueryFacts()
			if len(facts) != 2 {
				t.Fatalf("facts %+v", facts)
			}
			pair, str := facts[0], facts[1]
			if !pair.Resolved || pair.Subject != "Pair" || pair.SizeBytes != tc.pair || pair.Target != "linux-"+tc.arch || pair.Descriptor {
				t.Fatalf("pair %+v", pair)
			}
			if size, ok := a.ResolvedTypeSizeOf(a.types["Pair"]); !ok || size.String() != pair.SizeBytes {
				t.Fatalf("query %s differs from the compiler fold %v", pair.SizeBytes, size)
			}
			if !str.Resolved || str.SizeBytes != tc.str || !str.Descriptor || !strings.Contains(str.Display(), "descriptor size") {
				t.Fatalf("string %+v", str)
			}
			at, ok := a.LayoutQueryFactAt(pair.Source.File, pair.Source.Line, pair.Source.Column)
			if !ok || at.Display() != pair.Display() {
				t.Fatalf("position query %+v", at)
			}
			want := "Layout query `Pair.SizeOf` = " + tc.pair + " bytes (" + tc.shape + ") on linux-" + tc.arch + ", native-unstable"
			if pair.Display() != want {
				t.Fatalf("display %q, want %q", pair.Display(), want)
			}
		})
	}
	a := NewAnalyzer()
	analyzeLayoutQuerySource(t, a)
	planless := a.LayoutQueryFacts()
	if len(planless) != 2 {
		t.Fatalf("planless facts %+v", planless)
	}
	for _, fact := range planless {
		if fact.Resolved || !strings.Contains(fact.Display(), "unresolved (no target plan is selected)") {
			t.Fatalf("planless %+v", fact)
		}
	}
}
