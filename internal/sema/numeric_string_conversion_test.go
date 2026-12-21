package sema

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestNumericStringConversionIdentity checks that an explicit
// string(numericValue) records the compiler-known ToString identity it
// spells (types.md § 25.2(1)-(2)): signed and unsigned integers (byte
// included), float, decimal and a named numeric type through its family.
// Rules: rules/types/types.md — § 25.2(1)-(2).
func TestNumericStringConversionIdentity(t *testing.T) {
	source := ensureModuleForTest(`
type Count int range 0..1000

fn Run(n: int, b: byte, u: uint, f: float, d: decimal, c: Count) Result[uint, StringError] {
    let a := try string(n)
    let x := try string(b)
    let y := try string(u)
    let z := try string(f)
    let w := try string(d)
    let v := try string(c)
    return Ok(len(a) + len(x) + len(y) + len(z) + len(w) + len(v))
}
`)
	parsed := parser.New(lexer.New(source))
	program := parsed.ParseProgram()
	if len(parsed.Errors()) > 0 {
		t.Fatalf("parser errors: %v", parsed.Errors())
	}
	analyzer := NewAnalyzer()
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	want := map[string]string{
		"n": "CKM-TOSTRING-SIGNED-INTEGER", "b": "CKM-TOSTRING-UNSIGNED-INTEGER", "u": "CKM-TOSTRING-UNSIGNED-INTEGER",
		"f": "CKM-TOSTRING-FLOAT", "d": "CKM-TOSTRING-DECIMAL", "c": "CKM-TOSTRING-SIGNED-INTEGER",
	}
	seen := 0
	for _, statement := range program.Statements {
		_ = walk.Inspect(statement, func(node any) error {
			call, ok := node.(*ast.CallExpression)
			if !ok || len(call.Arguments) != 1 {
				return nil
			}
			callee, named := call.Callee.(*ast.Identifier)
			operand, simple := call.Arguments[0].(*ast.Identifier)
			if !named || !simple || callee.Value != "string" {
				return nil
			}
			id, resolved := analyzer.ResolvedNumericStringConversionOf(call)
			if !resolved || id != want[operand.Value] {
				t.Errorf("string(%s) = %q, %v; want %q", operand.Value, id, resolved, want[operand.Value])
			}
			seen++
			return nil
		})
	}
	if seen != len(want) {
		t.Fatalf("saw %d string(numericValue) conversions, want %d", seen, len(want))
	}
}
