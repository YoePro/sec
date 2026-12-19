package semantic

import (
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// String traversal builds at the native-track package: the string is read
// once before the loop, the condition block decodes one rune with
// string.decode-next from a hidden byte-offset cursor, and the optional
// index binding is a separate sequential counter.
// Rules: rules/control-flow/flowcontrol_for.md — § 19;
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 10-11.
func TestStringForBuildsDecodeLoop(t *testing.T) {
	source := `module main

fn Count(text: string) int {
    let mut total := 0
    for i, c in text {
        if c == ' ' {
            continue
        }
        total += i
    }
    for _ in text {
        total += 1
    }
    return total
}
`
	parsed := parser.New(lexer.NewWithFile(source, "string_loops.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	analyzer := sema.NewAnalyzer()
	if errors := analyzer.Analyze(parsed.Program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "main", SourceFiles: []string{"string_loops.sec"}, MaxPackage: 14})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	var count *Function
	for i := range module.Functions {
		if module.Functions[i].Name == "Count" {
			count = module.Functions[i]
		}
	}
	if count == nil {
		t.Fatal("function Count not built")
	}
	loops := 0
	for _, loop := range count.Loops {
		if loop.Kind != LoopForString {
			t.Fatalf("loop kind = %s, want %s", loop.Kind, LoopForString)
		}
		loops++
		var condition *Block
		for i := range count.Blocks {
			if count.Blocks[i].ID == loop.ConditionBlock {
				condition = count.Blocks[i]
			}
		}
		if condition == nil {
			t.Fatalf("loop %d has no condition block", loop.ID)
		}
		decodes := 0
		for _, op := range condition.Operations {
			if op.Kind == OpStringDecodeNext {
				decodes++
				if len(op.Results) != 3 {
					t.Fatalf("decode-next results = %d, want has, rune and next offset", len(op.Results))
				}
			}
		}
		if decodes != 1 {
			t.Fatalf("loop %d condition decodes %d times, want once", loop.ID, decodes)
		}
	}
	if loops != 2 {
		t.Fatalf("string loops = %d, want 2", loops)
	}
}
