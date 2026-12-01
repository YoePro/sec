package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// The same parameter contracts govern named, lambda, stored and generic
// function values, native spreads and reference argument preparation.
// Rules: rules/declarations/lambda-functions.md — §§4,7,11,30;
// rules/declarations/functions.md — §§9,13,28,37.
func TestCallableParameterContracts(t *testing.T) {
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for _, fixture := range []string{"valid", "invalid"} {
			source, err := os.ReadFile("../../testdata/sema/callable_parameter_contracts/" + fixture + "/main.sec")
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(string(source), "contracts.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithDepth(depth)
			for attempt := 0; attempt < 2; attempt++ {
				errors := a.Analyze(program)
				if fixture == "valid" {
					if len(errors) != 0 {
						t.Fatal(depth, errors)
					}
					continue
				}
				joined := ""
				for _, e := range errors {
					joined += e.Message + "\n"
				}
				for _, want := range []string{"explicit <- ownership transfer", "consumed by call", "fn(-> int)", "fn(...int)", "borrowed parameter"} {
					if !strings.Contains(joined, want) {
						t.Fatalf("missing %q (%s):\n%s", want, depth, joined)
					}
				}
			}
		}
	}
}

// Invocation preserves ordinary transactional moves and call-bounded borrow
// exclusivity even when the callable's concrete target is unknown.
// Rules: rules/memory/copy_move.md — §8.2; borrowing.md — §15.4;
// rules/declarations/lambda-functions.md — §§4,11.
func TestCallableParameterTransactions(t *testing.T) {
	for name, source := range map[string]string{
		"overlapping borrows":       "fn Use(f: fn(ref mut int, ref int) void) void {\n let mut x := 1\n f(x, x)\n}\n",
		"duplicate transfer":        "fn Use(f: fn(-> int, -> int) void) void {\n let x := 1\n f(<-x, <-x)\n}\n",
		"consuming environment":     "fn Take(-> x: int) void { discard x }\nfn Use() void {\n let f: -> fn(-> int) void := Take\n f(1)\n f(2)\n}\n",
		"contextual extra argument": "fn Use(f: fn(Option[int]) void) void { f(None, None) }\n",
	} {
		t.Run(name, func(t *testing.T) {
			if errors := analyzeSourceRaw(t, "module main\n"+source); len(errors) == 0 {
				t.Fatal("invalid indirect invocation accepted")
			}
		})
	}
	source := "module main\nfn Take(-> x: int) void { discard x }\nfn main() int {\n let f := Take\n let value := 1\n f(<-value, true)\n return value\n}\n"
	errors := analyzeSourceRaw(t, source)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "expects 1 arguments") {
		t.Fatal("invalid call committed its transfer", errors)
	}
	source = "module main\nfn Take(-> x: int) void { discard x }\nfn main() int {\n let f: -> fn(-> int) void := Take\n let held := ref f\n let value := 1\n f(<-value)\n discard held\n return value\n}\n"
	errors = analyzeSourceRaw(t, source)
	if len(errors) != 1 || strings.Contains(errors[0].Message, "value value was") {
		t.Fatal("borrowed callable rejection committed argument transfer", errors)
	}
}

// Ownership modes survive identity, inference and detached snapshots rather
// than aliasing another instance's metadata. Empty legacy mode slices are value.
// Rules: rules/declarations/lambda-functions.md — §11;
// rules/compiler/monomorphization.md — §8.3; compiler_analysis.md — immutable results.
func TestCallableParameterIdentityAndSnapshots(t *testing.T) {
	result := builtinType("void")
	plain := Type{Kind: FunctionType, FunctionParameterTypes: []Type{builtinType("int")}, FunctionReturnType: &result, FunctionRequirements: []string{}}
	consuming := plain
	consuming.FunctionParameterConsuming = []bool{true}
	if sameFunctionType(plain, consuming) || canonicalTypeIdentity(plain) == canonicalTypeIdentity(consuming) || functionTypeGraphContract(plain).ID == functionTypeGraphContract(consuming).ID {
		t.Fatal("erased argument ownership")
	}
	for _, mode := range []string{"reference", "variadic"} {
		contract := functionTypeGraphContract(consuming)
		contract.Parameters[0].Ref = mode == "reference"
		contract.Parameters[0].Variadic = mode == "variadic"
		contract.setIdentity()
		if validGraphCallableContract(contract, CallGraphScope{}) {
			t.Fatal("invalid exported parameter mode accepted", mode)
		}
	}
	value := plain
	value.FunctionParameterConsuming = []bool{false}
	if !sameFunctionType(plain, value) || canonicalTypeIdentity(plain) != canonicalTypeIdentity(value) {
		t.Fatal("ordinary mode depends on allocation")
	}
	for name, snapshot := range map[string]Type{
		"semantic":         semanticSnapshotType(consuming),
		"argument":         enumConversionTypeSnapshot(consuming),
		"substitution":     substituteGenericType(consuming, nil),
		"generic argument": substituteGenericType(Type{Kind: GenericType, Name: "T"}, map[string]Type{"T": consuming}),
	} {
		if !FunctionParameterIsConsuming(snapshot, 0) || !sameFunctionType(consuming, snapshot) {
			t.Fatal(name, snapshot)
		}
		snapshot.FunctionParameterConsuming[0] = false
		if !FunctionParameterIsConsuming(consuming, 0) {
			t.Fatal("aliased modes", name)
		}
	}
}

// Native typed lambda packs use ordinary pack binding, iteration, spreading
// and transfer rules; they remain ephemeral, structurally read-only owners.
// Rules: rules/declarations/lambda-functions.md — §30;
// rules/declarations/functions.md — §§28–38,38A(7).
func TestNativeVariadicLambdaContracts(t *testing.T) {
	valid := `module main
fn Count(items: ...int) uint { return items.Len }
fn main() void {
    let visit: fn(...int) uint := fn(items: ...int) uint {
        for value in items { discard value }
        return Count(items...)
    }
    discard visit()
    let values: int[2] := [1, 2]
    discard visit(values...)
    let transfer := fn(items: ...int) uint { return Count(<-items...) }
    discard transfer(1, 2)
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatal(errors)
	}
	for _, body := range []string{
		"let f := fn(items: ...int) void { items[0] = 3 }\n discard f",
		"let f := fn(items: ...int) int[] { return items }\n discard f",
		"let f := fn(items: ...int) uint {\n discard Count(<-items...)\n return items.Len\n}\n discard f",
		"let f := fn(items: ...Resource) Resource { return items[0] }\n discard f",
	} {
		source := "module main\ntype Resource struct { view: ref mut int }\nfn Count(items: ...int) uint { return items.Len }\nfn main() void {\n" + body + "\n}\n"
		if errors := analyzeSourceRaw(t, source); len(errors) == 0 {
			t.Fatal("invalid pack lambda accepted", body)
		}
	}
}
