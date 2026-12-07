package parser

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// TestDeclarationDropAudit preserves malformed declaration owners and later
// independent declarations without publishing absent statement-list entries.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46.
func TestDeclarationDropAudit(t *testing.T) {
	for _, broken := range []string{
		"type", "type Bad", "type struct Bad {}", "type Bad[T,,] struct {}", "type Bad int default", "unit",
		"enum", "enum Bad", "enum Bad { A(int), B }", "struct", "impl", "impl T implements", "interface", "interface Bad implements", "interface Bad",
		"fn", "fn Bad", "fn Bad(x:) void {}", "fn Bad(: int) void {}", "fn Bad(x int) void {}", "fn Bad[T,,]() void {}",
		"extern", "extern \"C\" ?", "extern \"C\" fn", "unsafe fn", "unsafe extern",
	} {
		t.Run(broken, func(t *testing.T) {
			result := New(lexer.NewWithFile(broken+"\nfn Next() int { return 7 }\n", "audit.sec")).Parse()
			if !result.HasErrors {
				t.Fatalf("malformed declaration accepted: %s", broken)
			}
			if functionNamed(result.Program, "Next") == nil {
				t.Fatalf("lost following declaration: %+v", result.Diagnostics)
			}
			if len(result.Program.Statements) < 2 {
				t.Fatal("malformed owner dropped")
			}
			if problem := findInvalidASTShape(result.Program); problem != "" {
				t.Fatal(problem)
			}
		})
	}
}

// TestDeclarationDropAuditInterfaceMembers retains good requirements on both
// sides of a failed member, with an explicit invalid-member record.
// Rules: rules/compiler/parser_recovery.md §§14,42.
func TestDeclarationDropAuditInterfaceMembers(t *testing.T) {
	for _, broken := range []string{"fn", "mut ?", "static ?", "property", "property Bad:", "event", "-> ?", "?"} {
		t.Run(broken, func(t *testing.T) {
			source := "interface I {\n fn Before() int\n " + broken + "\n fn After() int\n}\nfn Next() int { return 7 }\n"
			result := New(lexer.NewWithFile(source, "audit.sec")).Parse()
			if !result.HasErrors {
				t.Fatal("invalid member accepted")
			}
			declaration, ok := result.Program.Statements[0].(*ast.InterfaceDeclaration)
			if !ok {
				t.Fatalf("interface discarded: %T; %+v", result.Program.Statements[0], result.Diagnostics)
			}
			before, after := false, false
			for _, method := range declaration.Methods {
				before = before || method.Name.Value == "Before"
				after = after || method.Name.Value == "After"
			}
			retainedInvalid := len(declaration.InvalidMembers) > 0
			for _, property := range declaration.Properties {
				retainedInvalid = retainedInvalid || property.Type != nil && property.Type.Invalid
			}
			if !before || !after || !retainedInvalid || functionNamed(result.Program, "Next") == nil {
				t.Fatalf("lost requirements/invalid member: %+v; %+v", declaration, result.Diagnostics)
			}
		})
	}
}

// TestDeclarationDropAuditPropertyAccessors retains the independent accessor
// after malformed or duplicate accessor syntax.
// Rules: rules/compiler/parser_recovery.md §§14,43–44.
func TestDeclarationDropAuditPropertyAccessors(t *testing.T) {
	for _, body := range []string{
		"get ?\n set value {}", "set value ?\n get { return 1 }",
		"get { return 1 }\n ?\n set value {}", "get { return 1 }\n get {}\n set value {}",
	} {
		t.Run(body, func(t *testing.T) {
			source := "impl T {\n property P: int {\n " + body + "\n }\n fn After() int { return 1 }\n}\nfn Next() int { return 7 }\n"
			result := New(lexer.NewWithFile(source, "audit.sec")).Parse()
			if !result.HasErrors {
				t.Fatal("invalid accessor accepted")
			}
			impl, ok := result.Program.Statements[0].(*ast.ImplStatement)
			if !ok {
				t.Fatalf("impl lost: %T", result.Program.Statements[0])
			}
			var property *ast.PropertyDeclaration
			after := false
			for _, member := range impl.Members {
				switch member := member.(type) {
				case *ast.PropertyDeclaration:
					property = member
				case *ast.FunctionDeclaration:
					after = after || member.Name.Value == "After"
				}
			}
			if property == nil || !after || functionNamed(result.Program, "Next") == nil {
				t.Fatalf("lost property or siblings: %+v", result.Diagnostics)
			}
			if len(property.InvalidAccessors) == 0 || !property.InvalidAccessors[0].Recovery.Reported || property.InvalidAccessors[0].Recovery.Skipped == 0 {
				t.Fatal("malformed accessor lost its reported recovery range")
			}
			if body == "set value ?\n get { return 1 }" {
				if property.Getter == nil {
					t.Fatal("getter discarded")
				}
			} else if property.Setter == nil {
				t.Fatal("setter discarded")
			}
		})
	}
}

// TestDeclarationDropAuditImplMembers ensures no failed child is silently
// omitted by the impl member loop, and following methods remain available.
// Rules: rules/compiler/parser_recovery.md §§11,14,43–44.
func TestDeclarationDropAuditImplMembers(t *testing.T) {
	for _, broken := range []string{"?", "unsafe ?", "type", "unit", "enum", "fn", "unsafe fn", "static fn", "property", "property Bad", "event", "event Bad", "event Bad using", "fn Bad(x int) void {}", "type Bad[T,,] int"} {
		t.Run(broken, func(t *testing.T) {
			source := "impl T {\n fn Before() int { return 1 }\n" + broken + "\n fn After() int { return 1 }\n}\nfn Next() int { return 7 }\n"
			result := New(lexer.NewWithFile(source, "audit.sec")).Parse()
			impl, ok := result.Program.Statements[0].(*ast.ImplStatement)
			if !ok || !result.HasErrors {
				t.Fatalf("missing invalid impl: %+v", result.Diagnostics)
			}
			before, after, invalid := false, false, false
			for _, member := range impl.Members {
				switch member := member.(type) {
				case *ast.FunctionDeclaration:
					before = before || member.Name.Value == "Before"
					after = after || member.Name.Value == "After"
				case *ast.InvalidMember:
					invalid = invalid || member.Recovery != nil && member.Recovery.Reported
				case *ast.EventDeclaration:
					invalid = invalid || member.Storage == nil
				case *ast.TypeDeclStatement:
					invalid = invalid || len(result.Diagnostics) > 0
				}
			}
			if !before || !after || !invalid || functionNamed(result.Program, "Next") == nil {
				t.Fatalf("lost member or failure: %+v; %+v", impl, result.Diagnostics)
			}
		})
	}
}

// TestDeclarationAuditValidSignatures protects valid multiline callable types
// and trailing generic separators from the declaration-boundary recovery guard.
// Rules: rules/foundations/grammar.md — FunctionType, GenericParameterList;
// rules/compiler/parser_recovery.md §§7.3,65.
func TestDeclarationAuditValidSignatures(t *testing.T) {
	for _, source := range []string{
		"fn F[T,](value: T) T { return value }",
		"type Holder[T,] struct { Value: T }",
		"fn F(callback:\n fn(int) int) void {}",
		"extern \"C\"\n fn F() int",
		"interface I { property Callback:\n fn(int) int { get } }",
	} {
		result := New(lexer.New(source)).Parse()
		if result.HasErrors {
			t.Fatalf("valid signature rejected: %s: %+v", source, result.Diagnostics)
		}
	}
}
