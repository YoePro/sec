package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

func TestParseNativeVariadicFunctionParameter(t *testing.T) {
	parser := New(lexer.New(`
fn Sum(numbers: ...int) int {
	return 0
}
`))
	program := parser.ParseProgram()
	errors := parser.Errors()
	if len(errors) != 0 {
		t.Fatalf("parser errors = %v", errors)
	}

	function, ok := program.Statements[0].(*ast.FunctionDeclaration)
	if !ok {
		t.Fatalf("statement = %T, want function declaration", program.Statements[0])
	}
	if len(function.Parameters) != 1 || !function.Parameters[0].Variadic {
		t.Fatalf("parameters = %+v, want one native variadic parameter", function.Parameters)
	}
	if got := function.Parameters[0].Type.Name; got != "int" {
		t.Fatalf("variadic element type = %q, want int", got)
	}
}

func TestParseRejectsNonFinalNativeVariadicParameter(t *testing.T) {
	parser := New(lexer.New(`fn Invalid(values: ...int, suffix: int) void {}`))
	parser.ParseProgram()
	errors := parser.Errors()
	if len(errors) == 0 || !strings.Contains(errors[0], "variadic parameter must be last") {
		t.Fatalf("parser errors = %v, want final-parameter diagnostic", errors)
	}
}

// The bare final `...` belongs only to extern "C" signatures and must close
// the parameter list.
// Rules: rules/platform/ffi.md — §§ 26, 51.
func TestParseCVariadicMarker(t *testing.T) {
	for _, source := range []string{
		`unsafe extern "C" fn printf(format: RawPtr[c::char], ...) c::int`,
		`unsafe extern "C" fn printf(format: RawPtr[c::char], ..., ) c::int`,
		"unsafe extern \"C\" fn printf(\n    format: RawPtr[c::char],\n    ... // promoted\n) c::int",
	} {
		parser := New(lexer.New(source))
		program := parser.ParseProgram()
		if errors := parser.Errors(); len(errors) != 0 {
			t.Fatalf("%s: errors = %v", source, errors)
		}
		function, ok := program.Statements[0].(*ast.FunctionDeclaration)
		if !ok || function.CVariadic == nil || len(function.Parameters) != 1 {
			t.Fatalf("%s: declaration = %+v, want one parameter and a C variadic marker", source, program.Statements[0])
		}
	}
	for source, want := range map[string]string{
		`unsafe extern "C" fn F(a: c::int, ..., b: c::int) void`: "must be last",
		`unsafe extern "system" fn F(a: c::int, ...) void`:       "requires an extern \"C\" declaration",
		`fn F(a: int, ...) void {}`:                              "belongs only to an extern \"C\" declaration",
		`interface I { fn F(a: int, ...) void }`:                 "belongs only to an extern \"C\" declaration",
	} {
		parser := New(lexer.New(source))
		parser.ParseProgram()
		if errors := parser.Errors(); len(errors) != 1 || !strings.Contains(errors[0], want) {
			t.Errorf("%s: errors = %v, want one containing %q", source, errors, want)
		}
	}
}
