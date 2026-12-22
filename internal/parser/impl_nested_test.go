package parser

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// An impl written inside another is kept directly after it as the qualified
// impl it stands for, at every depth, under the owner's source selection.
// Rules: rules/declarations/impl.md — § 10; rules/declarations/attributes.md — § 16.
func TestNestedImplBecomesQualifiedImpl(t *testing.T) {
	p := New(lexer.New(`module main
@target(os: "linux")
impl A {
    impl B {
        impl C { }
        fn F() void { }
    }
    fn G() void { }
}
fn H() void { }
`))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("errors = %v", p.Errors())
	}
	want := []struct {
		target, owner string
		members       int
	}{{"A", "", 1}, {"A.B", "A", 1}, {"A.B.C", "A.B", 0}}
	if len(program.Statements) != len(want)+2 {
		t.Fatalf("statements = %d", len(program.Statements))
	}
	for index, expected := range want {
		impl, ok := program.Statements[index+1].(*ast.ImplStatement)
		if !ok || impl.Target.Name != expected.target || impl.NestedOwner != expected.owner || len(impl.Members) != expected.members || len(impl.Attributes) != 1 {
			t.Fatalf("statement %d = %+v", index+1, impl)
		}
	}
}
