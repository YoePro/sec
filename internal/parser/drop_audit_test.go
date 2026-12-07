package parser

import (
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// TestDropAuditRecovery checks committed malformed constructs against the public
// parse result: errors, retained source, later declarations, and deterministic
// diagnostics/recovery. Internal failure sentinels must not drop source owners.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,24–27,33–34,55–56,82.
func TestDropAuditRecovery(t *testing.T) {
	for _, group := range []struct {
		name  string
		cases []string
	}{
		{"statements", []string{
			"module", "import", "import alias", "fn Broken() void { let }",
			"fn Broken() void { let x: }", "fn Broken() void { let x = 1 }",
			"fn Broken() void { let x: int :<- y }", "fn Broken() void { let x <- y }",
			"fn Broken() void { let x := 1, ? }", "fn Broken() void { int mut x }",
			"fn Broken() void { int: x }", "fn Broken() void { int(x = 1, ? ) }",
			"fn Broken() void { unsafe }", "fn Broken() void { if }",
			"fn Broken() void { if true {} else ? }", "fn Broken() void { x = }",
			"fn Broken() void { try x = }", "fn Broken() void { try F() { Err(_) ? } }",
			"fn Broken() void { static ? }", "fn Broken() void { property X int {} }",
			"fn Broken() void { ? }",
		}},
		{"types-patterns", []string{
			"type Broken struct", "type Broken int range", "type Broken int range 1...3",
			"type Broken int in", "type Broken int in [1, ?]", "type Broken string minLen",
			"fn Broken() void { match x { ? => 1 } }",
			"fn Broken() void { match x { A. => 1 } }",
			"fn Broken() void { match x { A(ref ) => 1 } }",
			"fn Broken() void { match x { A(new) => 1 } }",
			"fn Broken() void { match x { A(x, y) => 1 } }",
			"fn Broken() void { match x { A { ? } => 1 } }",
			"fn Broken() void { match x { A where => 1 } }",
			"fn Broken() void { match x { A ? } }",
			"fn Broken() void { match x { A => } }",
		}},
		{"directives-attributes-asm", []string{
			"#", "#unknown", "#target", "#target(os: \"linux\",", "#target(os: \"linux\"", "#target(?)", "#target(cpu: \"x\")",
			"#target(os: \"linux\", os: \"linux\")", "#target(os \"linux\")",
			"#target(os: 1)", "#target(os: \"linux\" arch: \"amd64\")", "#target(os: \"linux\")",
			"@", "@unknown(1)", "fn Broken() void { asm }", "fn Broken() void { asm(1) }",
			"fn Broken() void { asm(\"nop\" }", "fn Broken() void { asm { ? } }",
			"fn Broken() void { asm { \"nop\" ? } }", "fn Broken() void { asm { \"nop\" other: 1 } }",
			"fn Broken() void { asm { \"nop\" inputs ? } }",
			"fn Broken() void { asm { \"nop\" outputs ? } }",
			"fn Broken() void { asm { \"nop\" clobbers ? } }",
		}},
	} {
		t.Run(group.name, func(t *testing.T) {
			for _, source := range group.cases {
				t.Run(source, func(t *testing.T) {
					source += "\nfn Next() int { return 7 }\n"
					first := New(lexer.NewWithFile(source, "audit.sec")).Parse()
					second := New(lexer.NewWithFile(source, "audit.sec")).Parse()
					if !first.HasErrors || len(first.Diagnostics) == 0 {
						t.Fatalf("malformed source accepted: %+v", first)
					}
					if functionNamed(first.Program, "Next") == nil {
						t.Fatalf("later declaration lost: %+v", first.Diagnostics)
					}
					if len(first.Program.Statements) < 2 {
						t.Fatalf("malformed construct dropped: %#v", first.Program)
					}
					if !reflect.DeepEqual(first.Diagnostics, second.Diagnostics) || !reflect.DeepEqual(first.Recovery, second.Recovery) {
						t.Fatal("nondeterministic recovery")
					}
				})
			}
		})
	}
}

// TestDropAuditRetainedOwners checks the actual invalid nodes, recovery events
// and retained contract children at the repaired boundaries, not only errors.
// Rules: rules/compiler/parser_recovery.md §§11,14,25–27,34.
func TestDropAuditRetainedOwners(t *testing.T) {
	for _, source := range []string{"module", "type Broken struct", "#target(os: \"linux\","} {
		result := New(lexer.NewWithFile(source+"\nfn Next() int { return 7 }\n", "audit.sec")).Parse()
		var recovery *ast.RecoveryInfo
		switch node := result.Program.Statements[0].(type) {
		case *ast.InvalidDeclaration:
			recovery = node.Recovery
		case *ast.InvalidStatement:
			recovery = node.Recovery
		default:
			t.Fatalf("%q: malformed owner is %T, want invalid node", source, node)
		}
		if recovery == nil || !recovery.Reported || recovery.DiagnosticID == "" || len(result.Recovery) == 0 {
			t.Fatalf("%q: missing recovery: %+v / %+v", source, recovery, result.Recovery)
		}
		if functionNamed(result.Program, "Next") == nil {
			t.Fatalf("%q: lost following declaration", source)
		}
	}
	for _, suffix := range []string{"", " default \"fallback\"", " maxLen 10"} {
		source := "type Broken string minLen" + suffix + "\nfn Next() int { return 7 }\n"
		result := New(lexer.NewWithFile(source, "audit.sec")).Parse()
		declaration, ok := result.Program.Statements[0].(*ast.TypeDeclStatement)
		if !ok {
			t.Fatalf("missing value lost declaration: %T", result.Program.Statements[0])
		}
		contract := declaration.Contract
		if list, ok := contract.(*ast.ContractList); ok {
			contract = list.Contracts[0]
		}
		marker, ok := contract.(*ast.MarkerContract)
		if !ok {
			t.Fatalf("lost minLen: %#v", contract)
		}
		invalid, ok := marker.Value.(*ast.InvalidExpression)
		if !ok || invalid.Recovery == nil {
			t.Fatalf("missing value not retained: %#v", marker.Value)
		}
		if suffix != "" {
			if suffix == " maxLen 10" {
				list, ok := declaration.Contract.(*ast.ContractList)
				if !ok || len(list.Contracts) != 2 {
					t.Fatalf("lost later contract: %#v", declaration.Contract)
				}
			} else if declaration.Default == nil {
				t.Fatal("lost default after missing value")
			}
		}
		if !result.HasErrors || functionNamed(result.Program, "Next") == nil {
			t.Fatalf("invalid boundary: %+v", result)
		}
	}
}

// TestDropAuditStatementSiblings prevents a failed committed statement from
// swallowing the next statement in the same block, not just the next function.
// Rules: rules/compiler/parser_recovery.md §§7.2,7.6,24,57.
func TestDropAuditStatementSiblings(t *testing.T) {
	for _, broken := range []string{"let", "let x:", "let x = 1", "int: x", "unsafe", "if", "x =", "try x =", "static ?", "asm", "asm(1)", "asm { ? }"} {
		t.Run(broken, func(t *testing.T) {
			source := "fn Broken() void {\n" + broken + "\nlet survivor := 7\n}\nfn Next() int { return 7 }\n"
			result := New(lexer.NewWithFile(source, "audit.sec")).Parse()
			fn := functionNamed(result.Program, "Broken")
			found := false
			if fn != nil && fn.Body != nil {
				for _, stmt := range fn.Body.Statements {
					if binding, ok := stmt.(*ast.LetStatement); ok && binding.Name != nil && binding.Name.Value == "survivor" {
						found = true
					}
				}
			}
			if !result.HasErrors || !found || functionNamed(result.Program, "Next") == nil {
				t.Fatalf("lost sibling: %+v", result.Diagnostics)
			}
		})
	}
}
