package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
)

// Rules: rules/foundations/grammar.md — §§ 9(5), 32(6), 36(3); rules/memory/unsafe.md — § 56.2
func TestMLIRFunctionBodies(t *testing.T) {
	source := `module main

mlir import "vendor/accelerator"

unsafe fn Add(a: int32, b: int32) int32 mlir {
    %r = arith.addi %a, %b : i32
}

unsafe fn Id[T](v: T) T require(task) mlir { x }

impl Box {
    unsafe fn Raw() void mlir {}
}

fn mlir(mlir: mlir) mlir { return mlir }
`
	p := New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("errors: %v", p.Errors())
	}
	imported, ok := program.Statements[1].(*ast.MLIRImportStatement)
	if !ok || imported.Dialect != "vendor/accelerator" || imported.Token.Lexeme != "mlir" || imported.ImportToken.Type != lexer.IMPORT || imported.PathToken.Line != 3 {
		t.Fatalf("dialect import: %#v", program.Statements[1])
	}
	add := program.Statements[2].(*ast.FunctionDeclaration)
	if add.Body != nil || add.MLIRBody == nil || !add.Unsafe || add.MLIRBody.Text.Lexeme != "\n    %r = arith.addi %a, %b : i32\n" ||
		add.MLIRBody.Marker.Lexeme != "mlir" || add.MLIRBody.Close.Type != lexer.RBRACE || add.EndToken != add.MLIRBody.Close {
		t.Fatalf("Add: %+v", add.MLIRBody)
	}
	id := program.Statements[3].(*ast.FunctionDeclaration)
	if id.MLIRBody == nil || id.ExecutionRequirements == nil || len(id.GenericParameters) != 1 {
		t.Fatalf("Id: %+v", id)
	}
	raw := program.Statements[4].(*ast.ImplStatement).Members[0].(*ast.FunctionDeclaration)
	if raw.MLIRBody == nil || raw.MLIRBody.Text.Type != "" || raw.MLIRBody.Close.Type != lexer.RBRACE {
		t.Fatalf("Raw: %+v", raw.MLIRBody)
	}
	if named := program.Statements[5].(*ast.FunctionDeclaration); named.Body == nil || named.MLIRBody != nil {
		t.Fatalf("a type named mlir became a marker: %+v", named)
	}
}

// Rules: rules/foundations/grammar.md — §§ 32(6), 36(3); rules/compiler/parser_recovery.md — § 85
func TestMisplacedMLIRFunctionBodies(t *testing.T) {
	for name, source := range map[string]string{
		"safe function":    "fn F() void mlir { a { } }",
		"safe method":      "impl Box { fn F() void mlir { a } }",
		"static method":    "impl Box { static fn F() void mlir { a } }",
		"extern":           "extern \"C\" fn F() void mlir { a }",
		"unsafe extern":    "unsafe extern \"C\" fn F() void mlir { a }",
		"interface":        "interface I { fn F() void mlir { a } }",
		"lambda":           "let f := fn(x: int) int mlir { a }",
		"nested in unsafe": "unsafe fn F() void {\n    let f := fn(x: int) int mlir { a }\n}",
	} {
		p := New(lexer.New("module main\n" + source + "\nfn After() void {}\n"))
		program := p.ParseProgram()
		diagnostics := p.Diagnostics()
		wantID := compilerdiagnostics.ParserMLIRBodyPlacement
		if name == "safe function" || name == "safe method" || name == "static method" {
			wantID = compilerdiagnostics.ParserMLIRRequiresUnsafe
		}
		if len(diagnostics) != 1 || diagnostics[0].ID != wantID || diagnostics[0].Primary.Lexeme != "mlir" {
			t.Errorf("%s: diagnostics %+v", name, diagnostics)
		}
		after, ok := program.Statements[len(program.Statements)-1].(*ast.FunctionDeclaration)
		if !ok || after.Name.Value != "After" {
			t.Errorf("%s: the following function was lost", name)
		}
	}
}

// Rules: rules/compiler/parser_recovery.md — § 85
func TestUnterminatedMLIRFunctionBody(t *testing.T) {
	p := New(lexer.New("module main\nunsafe fn F() void mlir {\n  a.b {\n  }\n\nfn After() void {}\n"))
	program := p.ParseProgram()
	diagnostics := p.Diagnostics()
	if len(diagnostics) != 1 || diagnostics[0].ID != compilerdiagnostics.LexerUnterminatedMLIRBody {
		t.Fatalf("diagnostics %+v", diagnostics)
	}
	if len(program.Statements) != 3 {
		t.Fatalf("statements: %d", len(program.Statements))
	}
	broken := program.Statements[1].(*ast.FunctionDeclaration)
	if broken.MLIRBody == nil || broken.MLIRBody.Close.Type != "" || broken.MLIRBody.Text.Lexeme != "\n  a.b {\n  }" {
		t.Fatalf("broken body: %+v", broken.MLIRBody)
	}
}

// Rules: rules/foundations/grammar.md — § 9(5)
func TestMalformedMLIRImport(t *testing.T) {
	for _, source := range []string{"mlir import vendor", "mlir import \"\"", "mlir import (\"a\")"} {
		p := New(lexer.New("module main\n" + source + "\nfn After() void {}\n"))
		program := p.ParseProgram()
		if len(p.Diagnostics()) != 1 {
			t.Errorf("%q: diagnostics %+v", source, p.Diagnostics())
		}
		if after, ok := program.Statements[len(program.Statements)-1].(*ast.FunctionDeclaration); !ok || after.Name.Value != "After" {
			t.Errorf("%q: the following function was lost", source)
		}
	}
	p := New(lexer.New("module main\nfn F() void {\n    mlir import \"a\"\n}\n"))
	if p.ParseProgram(); len(p.Errors()) == 0 || strings.Contains(strings.Join(p.Errors(), ""), "panic") {
		t.Errorf("a dialect import inside a function was accepted: %v", p.Errors())
	}
}

// LLVM IR is no function body, declaration or statement. The parser reports it
// and continues with the next declaration.
// Rules: rules/platform/inline_assembly.md — §§ 5, 156; rules/memory/unsafe.md — § 56.1(2).
func TestRawLLVMIsNoSourceForm(t *testing.T) {
	for name, source := range map[string]string{
		"llvm body":        "unsafe fn F(a: int32) int32 llvm {\n    %r = add i32 %a, %a\n    ret i32 %r\n}",
		"llvm ir body":     "unsafe fn F() void llvm ir {\n    ret void\n}",
		"llvm declaration": "llvm {\n    declare void @abort()\n}",
		"define":           "define i32 @f() {\n    ret i32 0\n}",
		"statement":        "unsafe fn F() void {\n    %r = add i32 1, 2\n}",
	} {
		t.Run(name, func(t *testing.T) {
			p := New(lexer.New("module main\n" + source + "\nfn After() void {}\n"))
			program := p.ParseProgram()
			if len(p.Errors()) == 0 {
				t.Fatal("raw LLVM IR is accepted")
			}
			last, ok := program.Statements[len(program.Statements)-1].(*ast.FunctionDeclaration)
			if !ok || last.Name.Value != "After" {
				t.Errorf("the next declaration is lost: %v", p.Errors())
			}
		})
	}
}
