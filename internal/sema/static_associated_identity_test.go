package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Associated immutable values resolve through their nominal owner, including
// qualified nested impls and concrete generic owners, rather than a short name.
// Declaration navigation keeps the source token, while the value type substitutes
// the concrete owner independently of other uses and source-file order.
// Rules: rules/declarations/static.md §§6,8,14;
// rules/declarations/impl.md §§9–10,22; rules/declarations/generics.md §17.
func TestAssociatedImmutableIdentity(t *testing.T) {
	sources := map[string]string{
		"types": `type Vehicle struct {}
 type Box[T] struct { value: T }
 type Other struct {}`,
		"owners": `impl Vehicle {
     static let Limit: int := 11
     type Engine struct {}
 }
 impl Box[T] {
     static let Limit: int := 33
     static let Empty: Option[T] := None
 }
 impl Other { static let Limit: int := 44 }`,
		"extension": `impl extends Vehicle { type Wheel struct {} }
 impl extends Vehicle.Engine { static let Extra: int := 55 }`,
		"nested": `impl Vehicle.Engine {
     static let Limit: int := 22
     type Core struct {}
     static fn Read() int { return Vehicle.Engine.Limit }
 }
 impl Vehicle.Wheel { static let Limit: int := 77 }`,
		"deep": `impl Vehicle.Engine.Core { static let Limit: int := 66 }`,
		"uses": `fn IntEmpty() Option[int] { return Box[int].Empty }
 fn StringEmpty() Option[string] { return Box[string].Empty }
 fn IntAgain() Option[int] { return Box[int].Empty }
 fn Read() int {
     return Vehicle.Limit + Vehicle.Engine.Limit + Vehicle.Engine.Read() +
         Box[int].Limit + Box[string].Limit + Other.Limit +
         Vehicle.Engine.Extra + Vehicle.Engine.Core.Limit + Vehicle.Wheel.Limit
 }`,
	}
	for _, order := range [][]string{
		{"types", "owners", "extension", "nested", "deep", "uses"},
		{"uses", "deep", "nested", "extension", "owners", "types"},
	} {
		t.Run(order[0], func(t *testing.T) {
			program := &ast.Program{}
			declarations := map[string]lexer.Token{}
			for _, name := range order {
				p := parser.New(lexer.NewWithFile("module main\n"+sources[name]+"\n", name+".sec"))
				part := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				program.Statements = append(program.Statements, part.Statements...)
				for _, statement := range part.Statements {
					if impl, ok := statement.(*ast.ImplStatement); ok {
						for _, member := range impl.Members {
							if binding, ok := member.(*ast.LetStatement); ok {
								declarations[impl.Target.Name+"."+binding.Name.Value] = binding.Name.Token
							}
						}
					}
				}
			}
			a := NewAnalyzer()
			if errors := a.Analyze(program); len(errors) != 0 {
				t.Fatal(errors)
			}
			seen := map[string]int{}
			ast.Visit(program, func(node any) bool {
				member, ok := node.(*ast.MemberExpression)
				if !ok {
					return true
				}
				owner := member.Object
				if indexed, ok := owner.(*ast.IndexExpression); ok {
					owner = indexed.Left
				}
				path, _ := typePathFromExpression(owner)
				key := path + "." + member.Property.Value
				declaration, associated := declarations[key]
				if !associated {
					return true
				}
				defs := a.DefinitionsAt(member.Property.Token.File, member.Property.Token.Line, member.Property.Token.Column)
				if len(defs) != 1 || defs[0] != declaration {
					t.Errorf("%s bound to %v, want %v", member.String(), defs, declaration)
				}
				typ, ok := a.TypeOf(member)
				if !ok {
					t.Errorf("missing concrete type for %s", member.String())
				}
				if member.Property.Value == "Empty" {
					argument := member.OwnerGenericArguments[0].Name
					if len(typ.TypeArgs) != 1 || typ.TypeArgs[0].Name != argument {
						t.Errorf("%s lost specialization: %+v", member.String(), typ)
					}
				}
				seen[key]++
				return true
			})
			for key := range declarations {
				if seen[key] == 0 {
					t.Errorf("no checked use of %s", key)
				}
			}
			// Reads must not overwrite the template with the last concrete argument.
			template := a.Symbols()["Box.Empty"].Type
			if len(template.TypeArgs) != 1 || template.TypeArgs[0].Name != "T" || template.TypeArgs[0].Kind != GenericType {
				t.Fatalf("template mutated: %+v", template)
			}
			for _, leaked := range []string{"Limit", "Empty", "Extra", "Engine", "Core", "Wheel"} {
				if _, ok := a.Symbols()[leaked]; ok {
					t.Errorf("associated value leaked: %s", leaked)
				}
				if _, ok := a.Types()[leaked]; ok {
					t.Errorf("associated type leaked: %s", leaked)
				}
			}
		})
	}
}

// Different owner arguments cannot satisfy each other's associated value types.
// Rules: rules/declarations/static.md §14; rules/declarations/generics.md §17.
func TestAssociatedImmutableSpecializationMismatch(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
 type Box[T] struct { value: T }
 impl Box[T] { static let Empty: Option[T] := None }
 fn Wrong() Option[int] { return Box[string].Empty }
 `)
	if len(errors) != 1 || errors[0].Message != "function Wrong must return Option[int], got Option[string]" {
		t.Fatal(errors)
	}
}

// Publishing a nested placeholder early must retain its defining module: it
// cannot authorize an ordinary primary impl in another module.
// Rules: rules/declarations/impl.md §§4,9–10,22.
func TestAssociatedImmutableNestedOwnerModule(t *testing.T) {
	program := &ast.Program{}
	for _, source := range []struct{ file, text string }{
		{"library.sec", "module library\ntype Vehicle struct {}\nimpl Vehicle { type Engine struct {} }\n"},
		{"app.sec", "module app\nimpl Vehicle.Engine { static let Forbidden: int := 1 }\n"},
	} {
		p := parser.New(lexer.NewWithFile(source.text, source.file))
		part := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		program.Statements = append(program.Statements, part.Statements...)
	}
	a := NewAnalyzer()
	errors := a.Analyze(program)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "must be declared in defining module library") {
		t.Fatal(errors)
	}
	if _, ok := a.Symbols()["Vehicle.Engine.Forbidden"]; ok {
		t.Fatal("foreign impl published an associated value")
	}
}
