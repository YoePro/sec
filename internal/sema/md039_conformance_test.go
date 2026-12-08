package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
)

// md039Plans collects the maximal concatenation plan of every concat root and
// the append plan of every `+=` in source, by function name.
func md039Plans(t *testing.T, source string) (*Analyzer, map[string][]StringConcatPlan) {
	t.Helper()
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, source)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	plans := map[string][]StringConcatPlan{}
	for root, plan := range analyzer.stringConcatPlans {
		site, ok := analyzer.stringMaterializationSites[root]
		name := "folded"
		if ok {
			node, _ := analyzer.CallGraph().Node(site.callable)
			name = node.Name
		}
		plans[name] = append(plans[name], plan)
	}
	for value := range analyzer.stringAppends {
		appended, _ := analyzer.ResolvedStringAppendOf(value)
		node, _ := analyzer.CallGraph().Node(analyzer.stringAppendSites[value].callable)
		name := node.Name
		plans[name] = append(plans[name], appended.Plan)
	}
	return analyzer, plans
}

// Bare char, rune and string operands of `+` and `+=` keep their approved
// meaning: each is its own segment kind and no hidden ToString() call (a
// materialized segment) is introduced.
// Rules: MD-039 § 7(1)6; rules/foundations/operators.md — §29.3.
func TestMD039BareTextOperandsHaveNoHiddenToString(t *testing.T) {
	_, plans := md039Plans(t, `module main

fn Concat(part: string, letter: char, scalar: rune) string {
    return "x" + part + letter + scalar
}

fn Append(part: string, letter: char, scalar: rune) string {
    let mut text := "x"
    text += part
    text += letter
    text += scalar
    return text
}
`)
	for _, name := range []string{"Concat", "Append"} {
		kinds := map[StringConcatSegmentKind]int{}
		for _, plan := range plans[name] {
			if !plan.Runtime {
				t.Fatalf("%s: a runtime operand was folded", name)
			}
			for _, segment := range plan.Segments {
				kinds[segment.Kind]++
				if segment.UserFunction != nil || segment.CompilerKnownID != "" {
					t.Fatalf("%s: hidden call in segment %+v", name, segment)
				}
			}
		}
		if kinds[StringConcatString] != 1 || kinds[StringConcatChar] != 1 || kinds[StringConcatRune] != 1 || kinds[StringConcatMaterialized] != 0 || kinds[StringConcatBuiltinFormatted] != 0 {
			t.Fatalf("%s: segment kinds %v", name, kinds)
		}
	}
}

// The ordinary and the try spelling of a fully folded concatenation give the
// same constant, with no runtime materialization site, allocation fact or
// string-materialization panic effect.
// Rules: MD-039 § 7(1)5, § 2(5); rules/foundations/operators.md — "Compile-time concatenation".
func TestMD039FoldedSpellingsAgree(t *testing.T) {
	analyzer, plans := md039Plans(t, `module main

fn Ordinary() string {
    return "a" + "ö" + 'c'
}

fn Protected() Result[string, StringError] {
    return Ok(try "a" + "ö" + 'c')
}
`)
	folded := plans["folded"]
	if len(folded) != 2 || len(plans) != 1 {
		t.Fatalf("plans %v", plans)
	}
	for _, plan := range folded {
		if plan.Runtime || plan.FoldedText != "aöc" {
			t.Fatalf("folded plan %+v", plan)
		}
	}
	for _, fact := range analyzer.AllocationContextFacts() {
		if fact.Kind == ArenaEffectStringMaterialization {
			t.Fatalf("folded text has an allocation fact %+v", fact)
		}
	}
	graph := analyzer.CallGraph()
	for _, name := range []string{"Ordinary", "Protected"} {
		for _, effect := range graph.EffectSummary(callGraphNodeIDByName(t, graph, name)).DirectEffects {
			if effect.Kind == EffectMayPanicStringMaterialization {
				t.Fatalf("%s: folded text may panic", name)
			}
		}
	}
}

// A panic of a user operation inside the text plan (an explicit panic in a
// called operand of + or +=) is not converted to StringError by a
// surrounding try: the protected form loses only its materialization panic,
// keeps the operand's own panic effect and still violates @noPanic.
// Rules: MD-039 § 7(2)7, § 3; rules/errors/errorhandling.md — §35.
func TestMD039OperandPanicIsNotConvertedToStringError(t *testing.T) {
	source := `module main

fn Boom() string {
    panic "boom"
}

fn Concat() Result[string, StringError] {
    return Ok(try "a" + Boom())
}

fn Called() Result[string, StringError] {
    let mut text := "x"
    try text += Boom()
    return Ok(text)
}
`
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, source)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	graph := analyzer.CallGraph()
	for name, want := range map[string]EffectKind{"Concat": EffectMayPanicExplicit, "Called": EffectMayPanicExplicit} {
		id := callGraphNodeIDByName(t, graph, name)
		found := false
		for _, effect := range graph.EffectSummary(id).DirectEffects {
			if effect.Kind == EffectMayPanicStringMaterialization {
				t.Fatalf("%s: protected materialization may panic", name)
			}
			found = found || effect.Kind == want
		}
		for _, cause := range graph.EffectSummary(id).PanicCauses {
			found = found || cause.Effect != nil && cause.Effect.Kind == want
		}
		if !found {
			t.Fatalf("%s: operand panic %s lost under try", name, want)
		}
	}
	noPanic := strings.NewReplacer("fn Concat", "@noPanic\nfn Concat", "fn Called", "@noPanic\nfn Called").Replace(source)
	messages := ""
	for _, err := range analyzeSourceRaw(t, noPanic) {
		messages += err.Message + "\n"
	}
	if strings.Contains(messages, "may-panic-string-materialization") || strings.Count(messages, "@noPanic") < 2 {
		t.Fatalf("@noPanic must reject the operand panics, not the protected materialization:\n%s", messages)
	}
	for root := range analyzer.stringConcatPlans {
		if _, call := root.(*ast.CallExpression); call {
			t.Fatal("a call operand became a concat root")
		}
	}
}
