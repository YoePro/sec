package defaults

import (
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Set default source edits keep the set carrier and bounded capacity, including
// named conversion syntax, instead of proposing a list constructor.
// Rules: rules/types/default_values.md — §31A, "LSP and tooling", "Named types".
func TestSetDefaultSource(t *testing.T) {
	base := sema.Type{Name: "set", Kind: sema.StructType, TypeArgs: []sema.Type{{Name: "int", Kind: sema.IntType}}, ConstArgs: []int64{3}}
	for _, tc := range []struct {
		typ  sema.Type
		want string
	}{
		{base, "set[int, 3] {}"},
		{sema.Type{Name: "Tags", Kind: sema.StructType, Named: true, NamedBase: &base, TypeArgs: base.TypeArgs, ConstArgs: base.ConstArgs}, "Tags(set[int, 3] {})"},
	} {
		got, ok := sourceDefault(tc.typ)
		if !ok || got != tc.want {
			t.Fatalf("got %q %v, want %q", got, ok, tc.want)
		}
		typeName := sourceTypeName(tc.typ)
		if tc.typ.Named {
			typeName = tc.typ.Name
		}
		p := parser.New(lexer.New("module main\ntype Tags set[int, 3]\nfn Use() void {\n    let value: " + typeName + " := " + got + "\n    discard value\n}"))
		a := sema.NewAnalyzer()
		errors := a.Analyze(p.ParseProgram())
		if len(p.Errors()) != 0 || len(errors) != 0 {
			t.Fatal(p.Errors(), errors)
		}
	}
}
