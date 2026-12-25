package semantic

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// constrainedArithmeticSource mirrors the core error types of
// sec/core/error.sec, which the test harness does not load.
const constrainedArithmeticSource = `module main

enum ContractKind { Range, MultipleOf, In, Even, Odd, Finite, MinLen, MaxLen, ExactLen, NotEmpty, Unique, Regex }

type ContractError union error {
    Violation { Kind: ContractKind, DeclarationIndex: uint },
    Arithmetic(ArithmeticError),
}

type Small int8 range 0..100

fn Tried(start: Small, n: Small) Small {
    let mut p := start
    try p += n { Err(_) => { return start } }
    return p
}

fn Untried(start: Small, n: Small) Small {
    let mut p := start
    p += n
    return p
}

fn main() int { return 0 }
`

// Under try, a failed operator of a constrained update becomes
// ContractError.Arithmetic and never the arithmetic panic; without try the
// panic of the underlying operator remains.
// Rules: rules/types/contracts.md — § 12(3); rules/foundations/operators.md — § 87(4).
func TestConstrainedUpdateArithmeticFailure(t *testing.T) {
	parsed := parser.New(lexer.NewWithFile(constrainedArithmeticSource, "sample.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal("parse errors")
	}
	// Only core source may declare the shape of a compiler-known error.
	parsed.Program.SourceProvenance = map[string]ast.SourceProvenance{"sample.sec": ast.SourceCore}
	analyzer := sema.NewAnalyzer()
	if errs := analyzer.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatalf("sema errors: %v", errs)
	}
	module, err := Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "main", SourceFiles: []string{"sample.sec"}, MaxPackage: 22})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, fn := range module.Functions {
		carried, panics := 0, 0
		for _, block := range fn.Blocks {
			reasons := map[ValueID]bool{}
			for _, op := range block.Operations {
				switch op.Kind {
				case OpArithmeticErrorFromReason:
					reasons[op.Results[0].ID] = true
				case OpUnionConstruct:
					if len(op.Operands) == 1 && reasons[op.Operands[0]] {
						carried++
					}
				case OpArithmeticFailure:
					panics++
				}
			}
		}
		switch fn.Name {
		case "Tried":
			if carried != 1 || panics != 0 {
				t.Errorf("Tried: %d carried failures and %d panics, want 1 and 0:\n%s", carried, panics, Format(module))
			}
		case "Untried":
			if carried != 0 || panics != 1 {
				t.Errorf("Untried: %d carried failures and %d panics, want 0 and 1", carried, panics)
			}
		}
	}
}
