package semantic

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// parseViewSource parses and analyzes one valid module.
func parseViewSource(t *testing.T, source string) (*ast.Program, *sema.Analyzer) {
	t.Helper()
	p := parser.New(lexer.NewWithFile(source, "view.sec"))
	parsed := p.Parse()
	if parsed.HasErrors {
		t.Fatal(p.Errors())
	}
	analyzer := sema.NewAnalyzer()
	if errs := analyzer.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	return parsed.Program, analyzer
}

// The text of a view is observed inside its own evaluation; a use that lets it
// outlive the view's borrow is rejected.
// Rules: rules/library/core-library.md — § 5.8; rules/memory/borrowing.md — § 5.5.
func TestStringViewTextStaysInsideItsEvaluation(t *testing.T) {
	program, analyzer := parseViewSource(t, `module main

fn First(view: StringView) rune {
    return view.RuneAt(uint(0))
}

fn Same(text: string) string {
    return text
}
`)
	module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", MaxPackage: 19})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, function := range module.Functions {
		var text ValueID
		for _, block := range function.Blocks {
			for index := range block.Operations {
				op := &block.Operations[index]
				if op.Kind == OpStringViewText {
					text = op.Results[0].ID
				} else if text != 0 && len(op.Operands) > 0 && op.Operands[0] == text {
					op.Kind = OpStringViewByteLength
					if err := verifyStringViewTextUses(function); err == nil || !strings.Contains(err.Error(), "escapes through") {
						t.Fatalf("got %v, want an escape", err)
					}
					return
				}
			}
		}
	}
	t.Fatal("no use of a view's text")
}

// A named shift count is read as its integer carrier while the shifted value
// keeps its own type.
// Rules: rules/foundations/operators.md — § 37(2)–(3).
func TestNamedShiftCountIsReadAsItsCarrier(t *testing.T) {
	_, module, err := buildWithPlan(t, `module main

type Wide uint8
type Count uint16

fn Left(value: Wide, count: Count) Wide {
    return value << count
}

fn Right(value: int32, count: Count) int32 {
    let mut result := value
    result >>= count
    return result
}
`, 64)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	shifts := 0
	for _, function := range module.Functions {
		types := map[ValueID]TypeID{}
		for _, parameter := range function.Parameters {
			types[parameter.Value.ID] = parameter.Value.Type
		}
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				for _, result := range op.Results {
					types[result.ID] = result.Type
				}
				if len(op.Operands) != 2 || !strings.Contains(string(op.Kind), "shift") {
					continue
				}
				shifts++
				if count, _ := module.Types.Lookup(types[op.Operands[1]]); count.Kind == TypeNamed {
					t.Errorf("%s shifts by a named value", op.Kind)
				}
			}
		}
	}
	if shifts != 2 {
		t.Fatalf("got %d shifts, want 2", shifts)
	}
}
