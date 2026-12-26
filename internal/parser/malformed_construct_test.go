package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// TestMalformedConstructKeepsItsDeclaration gives every construct with a
// delimiter or a type one malformed form. Each has one diagnostic, its own
// declaration stays in the program, and so does the function after it.
// Rules: rules/compiler/parser_recovery.md — §§ 7, 11, 14, 28–33, 37, 42–46, 63–66.
func TestMalformedConstructKeepsItsDeclaration(t *testing.T) {
	cases := []struct{ name, source string }{
		// unterminated constructs, closed by the later declaration
		{"struct", "type P struct {\n    x: int,\n"},
		{"enum", "type E enum {\n    A,\n    B,\n"},
		{"union", "type U union {\n    One(int),\n"},
		{"union payload", "type U union {\n    One(int\n}\n"},
		{"interface", "interface I {\n    fn F() int\n"},
		{"interface sig", "interface I {\n    fn F(a: int\n}\n"},
		{"fn params", "fn F(a: int, b: int\n"},
		{"fn params body", "fn F(a: int, b: int {\n    return 1\n}\n"},
		{"fn body", "fn F(a: int) int {\n    return a\n"},
		{"generic params", "fn F[T(a: int) int {\n    return a\n}\n"},
		{"generic type params", "type B[T struct {\n    x: T\n}\n"},
		{"attr args", "@stackBound(64\nfn F() void {\n}\n"},
		{"enum value", "type E enum {\n    A = ,\n    B,\n}\n"},
		{"test", "test \"x\" {\n    assert true\n"},
		{"import group", "import (\n    \"sec/io\"\n"},
		{"named list", "let q := [1, 2\n"},
		// statement level inside fn
		{"s if", "fn F(a: bool) void {\n    if a {\n        discard a\n}\n"},
		{"s while", "fn F(a: bool) void {\n    while a {\n        break\n}\n"},
		{"s for", "fn F() void {\n    for i in 0..3 {\n        discard i\n}\n"},
		{"s defer", "fn F() void {\n    defer {\n        return\n}\n"},
		{"s unsafe", "fn F() void {\n    unsafe {\n        return\n}\n"},
		{"s index", "fn F(a: int[3]) int {\n    return a[1\n}\n"},
		{"s slice", "fn F(a: int[3]) void {\n    let q := a[1..\n    discard q\n}\n"},
		{"s lambda params", "fn F() void {\n    let q := fn(a: int int { return a }\n    discard q\n}\n"},
		{"s lambda body", "fn F() void {\n    let q := fn(a: int) int { return a\n    discard q\n}\n"},
		{"s new", "fn F() void {\n    let q := new P(1, 2\n    discard q\n}\n"},
		{"s ok", "fn F() Result[int, E] {\n    return Ok(1\n}\n"},
		{"s err", "fn F() Result[int, E] {\n    return Err(E.A\n}\n"},
		{"s group", "fn F() int {\n    return (1 + 2\n}\n"},
		{"s array", "fn F() void {\n    let q := [1, 2\n    discard q\n}\n"},
		{"s struct lit", "fn F() void {\n    let q := P { x: 1\n    discard q\n}\n"},
		{"s generic call", "fn F() void {\n    let q := G[int(1)\n    discard q\n}\n"},
		{"s match", "fn F(a: int) void {\n    match a {\n        _ => { return }\n}\n"},
		{"s switch", "fn F(a: int) void {\n    switch a {\n        case 1:\n            return\n}\n"},
		{"s try", "fn F() void {\n    let q := try G() {\n        Err(_) => 0\n    discard q\n}\n"},
		{"s discard", "fn F() void {\n    discard G(\n}\n"},
		{"s assert", "fn F() void {\n    assert (true\n}\n"},
		// invalid types
		{"t ptr", "fn F(a: *) void {\n}\n"},
		{"t array len", "fn F(a: int[) void {\n}\n"},
		{"t array close", "fn F(a: int[3) void {\n}\n"},
		{"t map", "fn F(a: map[string,]) void {\n}\n"},
		{"t map open", "fn F(a: map[string) void {\n}\n"},
		{"t generic empty", "fn F(a: list[]) void {\n}\n"},
		{"t ref", "fn F(a: ref) void {\n}\n"},
		{"t ref mut", "fn F(a: ref mut) void {\n}\n"},
		{"t unit", "fn F(a: int<>) void {\n}\n"},
		{"t unit open", "fn F(a: int<rpm) void {\n}\n"},
		{"t unit op", "fn F(a: int<rpm/>) void {\n}\n"},
		{"t return", "fn F() ref {\n}\n"},
		{"t return generic", "fn F() Result[int, {\n    return 1\n}\n"},
		{"t alias arr", "type A int[\n"},
		{"t alias gen", "type A list[\n"},
		{"t field", "type P struct {\n    x: list[,\n    y: int,\n}\n"},
		{"t field ref", "type P struct {\n    x: ref,\n    y: int,\n}\n"},
		{"t payload", "type U union {\n    One(list[),\n    Two,\n}\n"},
		{"t let", "fn F() void {\n    let q: list[ := 1\n    discard q\n}\n"},
		{"t let empty", "fn F() void {\n    let q: := 1\n    discard q\n}\n"},
		{"t constraint", "fn F[T: ](a: T) void {\n}\n"},
		{"t constraint and", "fn F[T: A & ](a: T) void {\n}\n"},
		{"t fn type", "fn F(a: fn(int) void {\n}\n"},
		{"t fn type ret", "fn F(a: fn(int)) void {\n}\n"},
		{"t new", "fn F() void {\n    let q := new (1)\n    discard q\n}\n"},
		{"t conv", "fn F(a: int) void {\n    let q := list[](a)\n    discard q\n}\n"},
		{"t enum base", "type E enum [ {\n    A,\n}\n"},
		{"t extern", "extern \"C\" fn f(a: ) int\n"},
		{"t interface", "interface I {\n    fn F(a: ) int\n    fn G() int\n}\n"},
		{"t impl target", "impl {\n    fn F() int {\n        return 1\n    }\n}\n"},
		{"t impl gen", "impl Q[ {\n    fn F() int {\n        return 1\n    }\n}\n"},
		{"register", "type R register[32] {\n    A: bit[1]\n"},
		{"import entry", "import (\n    sec.io\n    \"sec/io\"\n)\n"},
		{"interface before type", "interface I {\n    fn F() int\n\ntype K struct { x: int }\n"},
		{"lambda in call", "fn F() void {\n    G(fn(a: int { return })\n}\n"},
		{"lambda without body", "fn F() void {\n    let q := fn(a: int) int\n    discard q\n}\n"},
		{"lambda without return type or body", "fn F() void {\n    let q := fn(a: int)\n    discard q\n}\n"},
		{"property type", "type Q struct { x: int }\nimpl Q {\n    property P:  {\n        get {\n            return 1\n        }\n    }\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"property list type", "type Q struct { x: int }\nimpl Q {\n    property P: list[ {\n        get {\n            return 1\n        }\n    }\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"interface property type", "interface I {\n    property P: {\n        get\n    }\n    fn G() int\n}\n"},
		{"event type", "type Q struct { x: int }\nimpl Q {\n    event Changed: Event[\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"static type", "type Q struct { x: int }\nimpl Q {\n    static let A: list[ := 1\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"init parameter type", "type Q struct { x: int }\nimpl Q {\n    init(a: ) {\n    }\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"init parameters", "type Q struct { x: int }\nimpl Q {\n    init(a: int {\n    }\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"init error type", "type Q struct { x: int }\nimpl Q {\n    init(a: int) list[ {\n    }\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"method return type", "type Q struct { x: int }\nimpl Q {\n    fn F(a: int) list[ {\n        return 1\n    }\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"implements type", "type Q struct { x: int }\nimpl Q implements list[ {\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"implements missing", "type Q struct { x: int }\nimpl Q implements {\n    fn G() int {\n        return 1\n    }\n}\n"},
		{"reference type", "fn F(a: ref list[) void {\n}\n"},
		{"pointer type", "fn F(a: *list[) void {\n}\n"},
		{"matrix type", "fn F(a: matrix[int, 2) void {\n}\n"},
		{"vector type", "fn F(a: vector[) void {\n}\n"},
		{"Result type", "fn F(a: Result[, int]) void {\n}\n"},
		{"Option type", "fn F(a: Option[) void {\n}\n"},
		{"sizeof type", "fn F() void {\n    let q := sizeof(list[)\n    discard q\n}\n"},
		{"cast type", "fn F(a: int) void {\n    let q := Option[(a)\n    discard q\n}\n"},
		{"static let type", "static let A: list[ := 1\n"},
		{"local pointer type", "fn F() void {\n    let q: * := 1\n    discard q\n}\n"},
		{"generic default", "fn F[T = ](a: T) void {\n}\n"},
		{"function type parameter", "fn F(a: fn(list[) int) void {\n}\n"},
	}
	for _, test := range cases {
		t.Run(strings.ReplaceAll(test.name, " ", "_"), func(t *testing.T) {
			source := "module main\n\n" + test.source + "\nfn Later() int {\n    return 2\n}\n"
			result := New(lexer.NewWithFile(source, "malformed.sec")).Parse()
			if len(result.Diagnostics) != 1 {
				t.Errorf("got %d diagnostics, want 1: %v", len(result.Diagnostics), result.Diagnostics)
			}
			later, retained := false, 0
			for _, statement := range result.Program.Statements {
				switch statement := statement.(type) {
				case *ast.ModuleStatement:
				case *ast.InvalidDeclaration, *ast.InvalidStatement:
					t.Errorf("the declaration was lost: %T", statement)
				case *ast.FunctionDeclaration:
					if statement.Name != nil && statement.Name.Value == "Later" {
						later = statement.Body != nil && len(statement.Body.Statements) == 1
						continue
					}
					retained++
				default:
					retained++
				}
			}
			if !later || retained == 0 {
				t.Errorf("later function kept: %v, declarations kept before it: %d; %v", later, retained, result.Diagnostics)
			}
		})
	}
}

// TestMalformedRegisterFieldKeepsItsSiblings recovers one register field at
// the next field, with and without the optional comma.
// Rules: rules/compiler/parser_recovery.md — §§ 7.2, 14; rules/foundations/grammar.md — § 46.
func TestMalformedRegisterFieldKeepsItsSiblings(t *testing.T) {
	fields := []string{
		"A bit[1]", "A: 0..3", "A: bit[]", "A: bit[1", "A: bit[1] read-only write-only",
		"A: bit[1] shadow noshadow", "A: bit[1] shadow read-only", "1: bit[1]", "A: bit[1] extra", "A: *",
	}
	for _, field := range fields {
		for _, separator := range []string{"\n", ",\n"} {
			source := "module main\n\ntype R register[32] {\n    First: bit[1]" + separator + "    " + field + separator +
				"    Last: bit[1]" + separator + "}\n\nfn Later() int {\n    return 2\n}\n"
			result := New(lexer.NewWithFile(source, "register.sec")).Parse()
			if len(result.Diagnostics) != 1 || len(result.Program.Statements) != 3 {
				t.Errorf("%q: %d statements, diagnostics %v", field+separator, len(result.Program.Statements), result.Diagnostics)
				continue
			}
			declaration, ok := result.Program.Statements[1].(*ast.TypeDeclStatement)
			if !ok || declaration.RegisterType == nil {
				t.Errorf("%q: register declaration lost", field+separator)
				continue
			}
			kept := declaration.RegisterType.Fields
			if len(kept) < 2 || kept[0].Name.Value != "First" || kept[len(kept)-1].Name.Value != "Last" {
				t.Errorf("%q: sibling fields lost: %d kept", field+separator, len(kept))
			}
		}
	}
}
