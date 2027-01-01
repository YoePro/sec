package parser

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"testing"
)

// TestCallableGuaranteeSyntax retains complete, ordered attachment sets for
// the shared formatter; value normalization and proof obligations belong to Sema.
// Rules: rules/foundations/grammar.md — §§14(12),27(8),101(5);
// rules/foundations/attributes.md — §§68(8–9),72(6),96–98.
func TestCallableGuaranteeSyntax(t *testing.T) {
	p := New(lexer.New("module main\n@stackBound(bytes:512,measurement:\"semantic\")\n@stackBound(bytes:1024)\n@noReentry\ntype C fn(int) int\n"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	declaration, ok := program.Statements[1].(*ast.TypeDeclStatement)
	if !ok || len(declaration.Attributes) != 3 {
		t.Fatalf("attachment lost: %#v", program.Statements[1])
	}
	if len(declaration.Attributes[0].Arguments) != 2 || len(declaration.Attributes[1].Arguments) != 1 {
		t.Fatal("stack measurement syntax lost")
	}
	for _, name := range []string{"noCopy", "noAlloc", "noPanic", "noBlock", "stackBound", "noReentry"} {
		info, ok := CompilerKnownAttribute(name)
		if !ok || !info.AllowedOn(AttributeTargetCallableType) {
			t.Fatalf("%s absent from callable registry", name)
		}
	}
	for _, name := range []string{"isr", "interrupt", "interruptSafe", "when", "target"} {
		info, _ := CompilerKnownAttribute(name)
		if info.AllowedOn(AttributeTargetCallableType) {
			t.Fatalf("%s accepted on callable type", name)
		}
	}
}

// TestCallableGuaranteeInterfaceSyntax preserves receiver modes, documentation
// and the execution requirement independently of callable guarantees.
// Rules: rules/foundations/grammar.md — §§27(8),101A; rules/foundations/attributes.md — §68(9).
func TestCallableGuaranteeInterfaceSyntax(t *testing.T) {
	p := New(lexer.New(`module main
interface I {
 /** Contract. */
 @stackBound(bytes: 64)
 @noReentry
 fn Read() int
 @noReentry
 mut fn Change() void
 @stackBound(bytes: 0)
 static fn Create() Self
}
@noBlock
@stackBound(bytes: 128)
type Callback fn(int) int require(thread)
fn After() void {}
`))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	iface := program.Statements[1].(*ast.InterfaceDeclaration)
	if len(iface.Methods) != 3 || len(iface.Methods[0].Attributes) != 2 || iface.Methods[1].ReceiverCapability != ast.ReceiverMutable || !iface.Methods[2].Static {
		t.Fatalf("method contracts lost: %#v", iface)
	}
	documented := false
	for _, doc := range program.Documentation {
		if doc.Declaration == iface.Methods[0] {
			documented = true
		}
	}
	if !documented {
		t.Fatal("method documentation lost")
	}
	decl := program.Statements[2].(*ast.TypeDeclStatement)
	if len(decl.Attributes) != 2 || decl.BaseType.ExecutionRequirements == nil {
		t.Fatal("callable requirements lost")
	}
}

// TestCallableGuaranteeInvalidRecovery rejects inline and noncallable targets
// without swallowing the next module declaration.
// Rules: rules/foundations/grammar.md — §§14(12),101(5);
// rules/compiler/parser_recovery.md — §§7,11,14,25,28.
func TestCallableGuaranteeInvalidRecovery(t *testing.T) {
	for _, source := range []string{
		"type C @noReentry fn() void",
		"fn Bad(value: @noReentry fn() void) void {}",
		"type S struct {\n Field: @noReentry fn() void\n}",
		"type C fn(@noReentry fn() void) void",
		"type C fn() @noReentry fn() void",
		"@noReentry interface I { fn F() void }",
		"@stackBound(bytes: 64) impl S { fn F() void {} }",
		"@noReentry type S struct {}",
		"@isr type C fn() void",
		"@when(true) type C fn() void",
		"@target(os: \"linux\") type C fn() void",
		"@noReentry type C ref fn() void",
		"@noReentry type C ref mut fn() void",
		"type C @noCopy fn() void",
		"fn Bad(value: @noCopy fn() void) void {}",
		"@noReentry\n@noReentry\ntype C fn() void",
		"@stackBound(bytes: , measurement: \"machine\")\ntype C fn() void",
	} {
		t.Run(source, func(t *testing.T) {
			p := New(lexer.New("module main\n" + source + "\nfn After() void {}\n"))
			program := p.ParseProgram()
			if len(p.Diagnostics()) == 0 {
				t.Fatal("invalid guarantee accepted")
			}
			found := false
			for _, stmt := range program.Statements {
				if fn, ok := stmt.(*ast.FunctionDeclaration); ok && fn.Name != nil && fn.Name.Value == "After" {
					found = true
				}
			}
			if !found {
				t.Fatalf("following declaration lost: %v", p.Errors())
			}
		})
	}
}

// TestCallableGuaranteeCapabilities keeps the callable authority prefix and
// nested callable parameter syntax independent of the declaration guarantees.
// Rules: rules/foundations/grammar.md — §§14(12),101; rules/foundations/attributes.md — §68(8).
func TestCallableGuaranteeCapabilities(t *testing.T) {
	for _, tc := range []struct {
		prefix     string
		capability ast.CallableCapability
	}{
		{"", ast.CallableShared}, {"mut ", ast.CallableMutable}, {"-> ", ast.CallableConsuming},
	} {
		p := New(lexer.New("module main\n@noReentry\ntype C " + tc.prefix + "fn(fn(int) int) void\n"))
		program := p.ParseProgram()
		checkParserErrors(t, p)
		decl := program.Statements[1].(*ast.TypeDeclStatement)
		if len(decl.Attributes) != 1 || decl.BaseType.FunctionCapability != tc.capability || len(decl.BaseType.FunctionParameterTypes) != 1 || decl.BaseType.FunctionParameterTypes[0].FunctionReturnType == nil {
			t.Fatalf("callable shape lost: %#v", decl)
		}
	}
}

// TestCallableGuaranteeInterfaceRecovery confines malformed attribute arguments
// to their requirement, retaining the next requirement and its own attributes.
// Rules: rules/foundations/grammar.md — §27(8); rules/compiler/parser_recovery.md — §§27,28.
func TestCallableGuaranteeInterfaceRecovery(t *testing.T) {
	p := New(lexer.New(`module main
interface I {
 @stackBound(bytes: , measurement: "machine")
 fn Broken() void
 @noReentry
 fn After() void
}
fn Outside() void {}
`))
	program := p.ParseProgram()
	if len(p.Diagnostics()) == 0 {
		t.Fatal("malformed argument accepted")
	}
	iface := program.Statements[1].(*ast.InterfaceDeclaration)
	if len(iface.Methods) != 2 || iface.Methods[1].Name.Value != "After" || len(iface.Methods[1].Attributes) != 1 || iface.Methods[1].Attributes[0].Name.Value != "noReentry" {
		t.Fatalf("following requirement lost or inherited attributes: %#v", iface)
	}
	if len(program.Statements) != 3 {
		t.Fatalf("outside declaration lost: %v", p.Errors())
	}
}
