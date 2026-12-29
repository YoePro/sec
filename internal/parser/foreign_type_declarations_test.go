package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Rules: rules/foundations/grammar.md — ForeignTypeDeclaration; rules/platform/ffi.md — §§ 15, 17, 51.
func TestParseForeignStructDeclarations(t *testing.T) {
	p := New(lexer.New(`module main
extern "C" type Point struct pack(1) {
    x: c::int,
    y: c::int,
}
extern "C" type Session struct
@noCopy
extern "C" type Handle struct { raw: RawPtr[Session], }
extern "C" type Value union {
    whole: c::int,
    part: c::short,
}
extern "C" type Last struct`))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	if len(program.Statements) != 6 {
		t.Fatalf("statements = %d", len(program.Statements))
	}
	for index, want := range []struct {
		name     string
		bodyless bool
		fields   int
	}{{"Point", false, 2}, {"Session", true, 0}, {"Handle", false, 1}, {"Value", false, 2}, {"Last", true, 0}} {
		declaration, ok := program.Statements[index+1].(*ast.TypeDeclStatement)
		if !ok || declaration.Name.Value != want.name || declaration.ForeignABI != "C" || declaration.Token.Type != lexer.EXTERN ||
			declaration.StructType.Bodyless != want.bodyless || declaration.StructType.Overlapping != (want.name == "Value") || len(declaration.StructType.Fields) != want.fields {
			t.Errorf("declaration %d = %+v", index, program.Statements[index+1])
		}
	}
}

// Rules: rules/platform/ffi.md — §§ 48, 51; rules/compiler/parser_recovery.md — §§ 7, 14.
func TestParseForeignTypeErrors(t *testing.T) {
	for _, test := range []struct{ source, want string }{
		{`type Point struct`, "expected next token to be"},
		{`extern "system" type Point struct { x: c::int, }`, "a foreign type declaration uses the C representation"},
		{`extern "C" type Box[T] struct { x: T, }`, "a C type has no type parameters"},
		{`extern "C" type Name string`, "only a struct, a union or an enum can be declared extern"},
		{`extern "C" type A enum uint8 { X = 1, }`, "selects the representation of a C enum"},
		{`extern "C" type A enum bit[8] { X = 1, }`, "selects the representation of a C enum"},
		{`extern "C" type A enum error { X = 1, }`, "a C enum is not a Sec error type"},
		{`extern "C" type A[T] enum { X = 1, }`, "a C type has no type parameters"},
		{`extern "C" type struct { x: c::int, }`, "type declaration name must come before struct"},
		{`unsafe extern "C" type Point struct { x: c::int, }`, "expected next token to be"},
	} {
		p := New(lexer.New("module main\n" + test.source + "\nfn main() int { return 0 }\n"))
		program := p.ParseProgram()
		if text := strings.Join(p.Errors(), "\n"); !strings.Contains(text, test.want) {
			t.Errorf("%s: errors = %q, want %q", test.source, text, test.want)
		}
		last, ok := program.Statements[len(program.Statements)-1].(*ast.FunctionDeclaration)
		if !ok || last.Name.Value != "main" {
			t.Errorf("%s: the following declaration was lost", test.source)
		}
	}
}

// Rules: rules/foundations/grammar.md — ForeignTypeDeclaration; rules/platform/ffi.md — § 19.
func TestParseForeignEnumDeclaration(t *testing.T) {
	p := New(lexer.New("module main\nextern \"C\" type Color enum { Red = 1, Green = 2, }\ntype Plain enum { A, }\n"))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	foreign, ok := program.Statements[1].(*ast.EnumDeclaration)
	if !ok || foreign.ForeignABI != "C" || foreign.Token.Type != lexer.EXTERN || len(foreign.Values) != 2 {
		t.Errorf("foreign enum = %+v", program.Statements[1])
	}
	if plain, ok := program.Statements[2].(*ast.EnumDeclaration); !ok || plain.ForeignABI != "" {
		t.Errorf("ordinary enum = %+v", program.Statements[2])
	}
}
