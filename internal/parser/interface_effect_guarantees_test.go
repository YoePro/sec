package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// MD-053 attachment: @noAlloc, @noPanic and @noBlock precede an individual
// shared, mutable or static interface method requirement and stay on that
// requirement in source order; documentation before the set still attaches
// to the method (MD053-T01-T08).
//
// Rules:
//   - rules/foundations/grammar.md — § 27 InterfaceMethod, § 27(7)
//   - rules/foundations/attributes.md — § 68(7)
//   - rules/declarations/interfaces.md — § 2 Amendment MD-053
func TestInterfaceMethodEffectGuarantees(t *testing.T) {
	p := New(lexer.New(`module main

interface Counter {
    fn Plain() int

    /** Reads the value. */
    @noAlloc
    @noPanic
    @noBlock
    fn Value() int

    @noBlock
    // a comment inside the set
    @noAlloc
    mut fn Reset() void

    @noPanic
    static fn Create() Self
}
`))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	iface := program.Statements[1].(*ast.InterfaceDeclaration)
	if len(iface.Methods) != 4 {
		t.Fatalf("methods = %d, want 4", len(iface.Methods))
	}
	names := func(fn *ast.FunctionDeclaration) string {
		result := []string{}
		for _, attribute := range fn.Attributes {
			result = append(result, attribute.Name.Value)
		}
		return strings.Join(result, ",")
	}
	for index, want := range []string{"", "noAlloc,noPanic,noBlock", "noBlock,noAlloc", "noPanic"} {
		if got := names(iface.Methods[index]); got != want {
			t.Errorf("method %d attributes = %q, want %q", index, got, want)
		}
	}
	if iface.Methods[2].ReceiverCapability != ast.ReceiverMutable || iface.Methods[2].Static {
		t.Errorf("mut fn Reset lost its receiver category")
	}
	if !iface.Methods[3].Static {
		t.Errorf("static fn Create lost its static category")
	}
	documented := false
	for _, attachment := range program.Documentation {
		if attachment.Declaration == iface.Methods[1] {
			documented = true
		}
	}
	if !documented {
		t.Errorf("documentation before the attribute set did not attach to Value")
	}
}

// Only the three verified effect guarantees may precede a method
// requirement; they cannot annotate a property, an event or the whole
// interface, a duplicate keeps its ordinary diagnostic, and the following
// member is still parsed (MD053-T09-T12).
//
// Rules:
//   - rules/foundations/attributes.md — § 68(7), "Duplicate attributes"
//   - rules/declarations/interfaces.md — § 2 Amendment MD-053
func TestInterfaceMethodEffectGuaranteesRejected(t *testing.T) {
	for _, check := range []struct {
		name, body string
		id         string
		want       string
		methods    int
	}{
		{"duplicate", "    @noAlloc\n    @noAlloc\n    fn Value() int\n", diagnostics.AttributeDuplicate, "duplicate attribute @noAlloc", 1},
		{"other attribute", "    @isr\n    fn Value() int\n", diagnostics.AttributeNotAllowedOnTarget, "@isr may only annotate a function or method", 1},
		{"property", "    @noAlloc\n    property Count: int {\n        get\n    }\n    fn Value() int\n", diagnostics.AttributeNotAllowedOnTarget, "@noAlloc may only precede an interface method requirement", 1},
		{"event", "    @noBlock\n    event Pressed[int]\n", diagnostics.AttributeNotAllowedOnTarget, "@noBlock may only precede an interface method requirement", 0},
	} {
		t.Run(check.name, func(t *testing.T) {
			p := New(lexer.New("module main\n\ninterface Counter {\n" + check.body + "}\n"))
			program := p.ParseProgram()
			found := false
			for _, diagnostic := range p.Diagnostics() {
				if diagnostic.ID == check.id && strings.Contains(diagnostic.Message, check.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing %s %q in %v", check.id, check.want, p.Errors())
			}
			var iface *ast.InterfaceDeclaration
			for _, statement := range program.Statements {
				if declaration, ok := statement.(*ast.InterfaceDeclaration); ok {
					iface = declaration
				}
			}
			if iface == nil || len(iface.Methods) != check.methods {
				t.Fatalf("interface recovery lost members: %#v", iface)
			}
		})
	}

	p := New(lexer.New("module main\n\n@noAlloc\ninterface Counter {\n    fn Value() int\n}\n"))
	p.ParseProgram()
	found := false
	for _, diagnostic := range p.Diagnostics() {
		if diagnostic.ID == diagnostics.AttributeNotAllowedOnTarget && strings.Contains(diagnostic.Message, "@noAlloc may only annotate") {
			found = true
		}
	}
	if !found {
		t.Fatalf("@noAlloc on a whole interface was not rejected: %v", p.Errors())
	}
}
