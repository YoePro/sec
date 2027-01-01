package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// string.FromByteArray and string.FromRuneArray materialize a new string in
// the ambient allocation context: each call is a string-materialization
// allocation site, so @noAlloc rejects it and a target without an allocation
// context reports S1098. Allocation failure is their StringError.Allocation
// result, so neither publishes a materialization panic.
// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
// — §§ 2.6, 4.6; rules/memory/allocation.md — §§ 3(1), 17, 24.
func TestStringConstructorsAllocate(t *testing.T) {
	source := `module main

fn Bytes(data: byte[]) Result[string, StringError] {
    return Ok(try string.FromByteArray(ref data))
}

fn Runes(data: rune[]) Result[string, StringError] {
    return Ok(try string.FromRuneArray(ref data))
}
`
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, source)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	graph := analyzer.CallGraph()
	requirements := analyzer.AllocationContextRequirements()
	for _, name := range []string{"Bytes", "Runes"} {
		id := callGraphNodeIDByName(t, graph, name)
		sites := 0
		for _, fact := range analyzer.AllocationContextFacts() {
			if fact.Callable == id && fact.Kind == ArenaEffectStringMaterialization {
				sites++
				if !fact.ContextKnown || !fact.Context.Available {
					t.Fatalf("%s: hosted context lost: %+v", name, fact)
				}
			}
		}
		if sites != 1 || requirements[id] != AllocationContextRequired {
			t.Fatalf("%s: %d allocation sites, context %s", name, sites, requirements[id])
		}
		for _, effect := range graph.EffectSummary(id).DirectEffects {
			if effect.Kind == EffectMayPanicStringMaterialization {
				t.Fatalf("%s: a Result-returning materializer may panic", name)
			}
		}
	}

	noAlloc := strings.NewReplacer("fn Bytes", "@noAlloc\nfn Bytes", "fn Runes", "@noAlloc\nfn Runes").Replace(source)
	messages := ""
	for _, err := range analyzeSourceRaw(t, noAlloc) {
		messages += err.Message + "\n"
	}
	for _, name := range []string{"Bytes", "Runes"} {
		if !strings.Contains(messages, "function "+name+" does not satisfy @noAlloc") {
			t.Fatalf("@noAlloc accepted %s:\n%s", name, messages)
		}
	}
	noPanic := strings.NewReplacer("fn Bytes", "@noPanic\nfn Bytes", "fn Runes", "@noPanic\nfn Runes").Replace(source)
	if errors := analyzeSourceRaw(t, noPanic); len(errors) != 0 {
		t.Fatal(errors)
	}

	result := parser.New(lexer.NewWithFile(source, "constructors.sec")).Parse()
	bare := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{TargetOS: "baremetal", TargetArch: "cortex-m3", Profile: "noalloc", Allocation: layout.AssumedAllocation("noalloc"), PointerWidthBits: 32})
	missing := 0
	for _, err := range bare.Analyze(result.Program) {
		if err.ID == diagnostics.StringMaterializationWithoutAllocationContext {
			missing++
		}
	}
	if missing != 2 {
		t.Fatalf("%d S1098 diagnostics on a no-allocation target, want 2", missing)
	}
}
