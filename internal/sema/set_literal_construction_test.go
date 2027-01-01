package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

const setConstructionPrelude = `module main

type Token struct {
	id: int,
}

impl Token {
	free {
	}
}

`

func analyzeSetConstruction(t *testing.T, body string, profile string) (*Analyzer, *ast.Program, []Error) {
	t.Helper()
	p := parser.New(lexer.New(setConstructionPrelude + body + "\nfn main() int {\n\treturn 0\n}\n"))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	analyzer := NewAnalyzer()
	if profile != "" {
		analyzer.AssumeAllocationPolicy(profile)
	}
	return analyzer, program, analyzer.Analyze(program)
}

func setLiteralsOf(program *ast.Program) []*ast.SetLiteral {
	var literals []*ast.SetLiteral
	ast.Visit(program, func(node any) bool {
		if literal, ok := node.(*ast.SetLiteral); ok {
			literals = append(literals, literal)
		}
		return true
	})
	return literals
}

// MD-137 construction plan: a nonempty set literal publishes one transfer
// action per source element in evaluation order (an explicit <- moves and
// consumes the source), the bounded capacity of set[T, N], the active
// allocation context and whether try protects it; an empty literal is no
// construction (MD137 T13-T17, T23, T25-T27 Sema facts).
//
// Rules:
//   - rules/collections/collections.md — §15.1A(2)–(4), (6)–(7)
func TestSetLiteralConstructionPlan(t *testing.T) {
	analyzer, program, errors := analyzeSetConstruction(t, `fn F() Result[void, CollectionError] {
	let a := Token { id: 1 }
	let owned := { <-a }
	let bounded := try set[int, 2] { 1, 1, 2 }
	let empty: set[int] := {}
	discard owned
	discard bounded
	discard empty
	return Ok()
}
`, "")
	if len(errors) != 0 {
		t.Fatalf("valid construction rejected: %v", errors)
	}
	literals := setLiteralsOf(program)
	if len(literals) != 3 {
		t.Fatalf("set literals = %d", len(literals))
	}
	owned, ok := analyzer.ResolvedSetLiteralPlanOf(literals[0])
	if !ok || len(owned.Elements) != 1 || owned.Elements[0] != ArrayTransferMove || owned.Protected || owned.Capacity != nil || !owned.Allocation.Available {
		t.Fatalf("owned plan = %+v", owned)
	}
	bounded, ok := analyzer.ResolvedSetLiteralPlanOf(literals[1])
	if !ok || len(bounded.Elements) != 3 || !bounded.Protected || bounded.Capacity == nil || bounded.Capacity.Int64() != 2 || typeDisplayName(bounded.FailureType) != "CollectionError" {
		t.Fatalf("bounded plan = %+v", bounded)
	}
	if _, ok := analyzer.ResolvedSetLiteralPlanOf(literals[2]); ok {
		t.Fatal("an empty set literal is not a construction")
	}

	_, _, errors = analyzeSetConstruction(t, `fn F() void {
	let a := Token { id: 1 }
	let s := { <-a }
	discard s
	let id := a.id
	discard id
}
`, "")
	if len(errors) == 0 || !strings.Contains(errors[0].Message, "use of moved value a") {
		t.Fatalf("moved element source stayed available: %v", errors)
	}
}

// Ordinary construction may panic with CollectionConstructionFailure and
// allocates; try makes it a CollectionError failure point without removing
// allocation, so @noPanic accepts a handled protected literal while @noAlloc
// rejects both; an empty set has no allocation or panic effect; a profile
// without an allocation context rejects nonempty construction
// (MD137 T04-T06, T18-T20, T61-T63).
//
// Rules:
//   - rules/collections/collections.md — §15.1A(5)
//   - rules/memory/allocation.md — §10(6)(MD-137)
//   - rules/errors/panic.md — §13(1)(MD-137)
func TestSetLiteralConstructionModesAndEffects(t *testing.T) {
	valid := `@noPanic
fn Protected() void {
	let s := try { 1, 2 } {
		Err(error) => {
			let reason: CollectionError := error
			discard reason
			return
		}
	}
	discard s
}

fn Propagated() Result[int, CollectionError] {
	let s := try set[int, 2] { 1, 2 }
	discard s
	return Ok(0)
}

@noAlloc
@noPanic
fn Empty() void {
	let s: set[int] := {}
	discard s
}
`
	if _, _, errors := analyzeSetConstruction(t, valid, ""); len(errors) != 0 {
		t.Fatalf("valid construction modes rejected: %v", errors)
	}

	for name, check := range map[string]struct{ body, id, want, profile string }{
		"ordinary may panic":         {"@noPanic\nfn F() void {\n\tlet s := { 1 }\n\tdiscard s\n}\n", diagnostics.NoPanicViolation, "may-panic-collection-construction", ""},
		"try still allocates":        {"@noAlloc\nfn F() void {\n\tlet s := try { 1 } {\n\t\tErr(error) => {\n\t\t\tdiscard error\n\t\t\treturn\n\t\t}\n\t}\n\tdiscard s\n}\n", diagnostics.NoAllocViolation, "reachable allocation", ""},
		"bodyless try needs channel": {"fn F() void {\n\tlet s := try { 1 }\n\tdiscard s\n}\n", "", "CollectionError", ""},
		"no allocation context":      {"fn F() void {\n\tlet s := { 1 }\n\tdiscard s\n}\n", "", "set literal construction needs an allocation context", "noalloc"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, errors := analyzeSetConstruction(t, check.body, check.profile)
			for _, err := range errors {
				if (check.id == "" || err.ID == check.id) && strings.Contains(err.Message, check.want) {
					return
				}
			}
			t.Fatalf("missing %s %q in %v", check.id, check.want, errors)
		})
	}
	if definition, ok := diagnostics.PanicReasonByID(diagnostics.PanicReasonCollectionConstructionFailure); !ok || definition.Name != "CollectionConstructionFailure" {
		t.Fatalf("panic reason 13 = %+v", definition)
	}
}
