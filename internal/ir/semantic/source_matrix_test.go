package semantic

import (
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestLambdaMatrixBuilds checks that every valid program of the lambda matrix
// has a Semantic IR module that verifies and is the same each time.
// Rules: rules/declarations/lambda-functions.md — §§ 35, 38, 44; rules/compiler/semantic_ir.md — §§ 62, 74.
func TestLambdaMatrixBuilds(t *testing.T) {
	buildSourceMatrix(t, "lambda_matrix")
}

// TestGenericMatrixBuilds checks the same of generic programs, whose module
// holds concrete instances only.
// Rules: rules/declarations/generics.md — §§ 25–27, 34; rules/compiler/generics_lowering.md — § 1.
func TestGenericMatrixBuilds(t *testing.T) {
	buildSourceMatrix(t, "generic_matrix")
}

// buildSourceMatrix builds every valid program of one matrix twice.
// Rules: rules/compiler/compiler_testing.md — §§ 33, 64.
func buildSourceMatrix(t *testing.T, matrix string) {
	t.Helper()
	cases, err := testsupport.LoadSourceMatrix("../../../testdata/" + matrix)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range cases {
		// A Result brings in the error types of the core modules, which this
		// package does not load; cmd/compiler builds and runs those programs.
		if test.Want != "" || strings.Contains(test.Source, "Result[") || strings.Contains(test.Source, ".ToString()") {
			continue
		}
		t.Run(test.Name, func(t *testing.T) {
			first := ""
			for range 2 {
				module, err := functionValueModule(t, test.Source)
				if err != nil {
					t.Fatal(err)
				}
				if err := Verify(module); err != nil {
					t.Fatal(err)
				}
				if err := VerifyGenericClosure(module); err != nil {
					t.Fatal(err)
				}
				text := Format(module)
				if first != "" && text != first {
					t.Error("two builds differ")
				}
				first = text
			}
		})
	}
}

// TestLambdaOwnsItsParameters checks that a lambda body destroys the parameter
// it owns, also when the function around it has one of the same name.
// Rules: rules/declarations/lambda-functions.md — § 4; rules/memory/destruction.md — §§ 6.1, 9.2.
func TestLambdaOwnsItsParameters(t *testing.T) {
	module, err := functionValueModule(t, `module main
type Res struct { N: int }
impl Res { free { } }
fn outer(->r: Res) int {
    let take := fn(->r: Res) int { return r.N }
    return take(Res { N: 2 }) + r.N
}
fn main() int { return outer(Res { N: 1 }) }
`)
	if err != nil {
		t.Fatal(err)
	}
	bodies := 0
	for _, fn := range module.Functions {
		if len(fn.Parameters) != 1 || fn.Parameters[0].Name != "r" {
			continue
		}
		bodies++
		tracked := 0
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpCleanupTrackOwned {
					tracked++
				}
			}
		}
		if want := 1; tracked < want {
			t.Errorf("%s tracks %d owners, want its parameter", fn.ID, tracked)
		}
	}
	if bodies != 2 {
		t.Errorf("%d functions own r, want outer and its lambda", bodies)
	}
}
