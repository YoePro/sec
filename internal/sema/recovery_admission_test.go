package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	astwalk "sec/internal/ast/walk"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// An invalid argument is quarantined before earlier arguments execute. Later
// valid operations still consume the same owner, and retain independent errors.
// Rules: rules/compiler/parser_recovery.md §§15,76.2–76.4,82.3.
func TestRecoveryAdmissionRejectsWholeOperation(t *testing.T) {
	for _, operation := range []string{
		"Take(<-token, +)",
		"let broken: int := Take(<-token, +)",
		"let broken := Take(<-token, +)\n discard broken",
		"let broken := Pair { value: Take(<-token, 1), @ }",
		"let broken := [Take(<-token, 1), +]",
		"if Take(<-token, +) == 1 { discard 1 }",
		"while Take(<-token, +) == 1 { break }",
		"let broken := capture(<-token) fn() int { return + }",
		"let mut destination := 1\n destination = Take(<-token, +)",
		"let broken := ref (Take(<-token, +))",
		"discard unsafe Take(<-token, +)",
		"Take(<-token, 1",                 // retained call with a virtual closing parenthesis
		"let broken := (Take(<-token, 1)", // grouping reuses the call pointer
		"let broken := [Take(<-token, 1)", // retained unterminated array literal
	} {
		t.Run(operation, func(t *testing.T) {
			source := blockExpressionPrelude + `
type Pair struct { value: int }
fn Take(-> token: Token, n: int) int { discard token return n }
fn Work() void {
 let token := Token { id: 1 }
 ` + operation + `
 Sink(<-token)
 let independent: int := false
}

fn Later() int { return true }
`
			p := parser.New(lexer.New(source))
			program := p.ParseProgram()
			if len(p.Errors()) == 0 {
				t.Fatal("fixture did not exercise recovery")
			}
			a := NewAnalyzer()
			errors := a.Analyze(program)
			if len(errors) != 2 {
				t.Fatalf("want only the two independent type errors; got %+v (parser: %v)", errors, p.Errors())
			}
			for _, err := range errors {
				if !strings.Contains(err.Message, "bool") {
					t.Fatalf("dependent error: %+v", err)
				}
			}
			for _, site := range a.callGraph.sites {
				if site.Source.Lexeme == "Take" {
					t.Fatalf("invalid operation published a call: %+v", site)
				}
			}
		})
	}
}

// A malformed signature is not shortened into a valid overload, and an
// invalid binding/call keeps ErrorType rather than causing name/type cascades.
// Rules: rules/compiler/parser_recovery.md §§15,76.2–76.3.
func TestRecoveryAdmissionInvalidSignatureIsNotCandidate(t *testing.T) {
	p := parser.New(lexer.New(`module main
fn Broken(value:) int { return 1 }
fn Work() void {
 let result := Broken(1)
 discard result
 let independent: int := false
}
`))
	program := p.ParseProgram()
	if len(p.Errors()) == 0 {
		t.Fatal("fixture did not exercise recovery")
	}
	a := NewAnalyzer()
	errors := a.Analyze(program)
	if len(a.functions["Broken"]) != 0 {
		t.Fatal("invalid signature became an overload", a.functions["Broken"])
	}
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "bool") {
		t.Fatal(errors)
	}
	p = parser.New(lexer.New("module main\nfn Same(value:) int { return 1 }\nfn Same(value: int) int { return value }\nfn Work() int { return Same(1) }\n"))
	program = p.ParseProgram()
	a = NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 || len(a.functions["Same"]) != 1 {
		t.Fatal("an invalid declaration contaminated a valid overload", errors, a.functions["Same"])
	}
}

// The retained invalid return cannot establish a cleanup edge, validated
// noncontinuation, or a dependent missing-return diagnostic. A valid sibling
// after it remains analyzable instead of becoming unreachable.
// Rules: rules/compiler/parser_recovery.md §§15,76.2,76.4.
func TestRecoveryAdmissionInvalidReturnDoesNotTerminate(t *testing.T) {
	p := parser.New(lexer.New(`module main
fn Work() int {
 return @
 let independent: int := false
}
`))
	program := p.ParseProgram()
	if len(p.Errors()) == 0 {
		t.Fatal("fixture did not exercise recovery")
	}
	a := NewAnalyzer()
	errors := a.Analyze(program)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "bool") {
		t.Fatal(errors)
	}
	fn := program.Statements[1].(*ast.FunctionDeclaration)
	ret := fn.Body.Statements[0]
	if _, ok := a.ResolvedStatementFlowOf(ret); ok {
		t.Fatal("invalid return published validated flow")
	}
	if flow := a.statementFlow(ret); !flow.CanFallThrough || flow.DefinitelyReturns {
		t.Fatal(flow)
	}
}

// Every retained invalid-node shape is rejected even beneath a composite
// operation. A valid function body is a separate traversal region; invalid
// body statements cannot erase the surrounding declaration's stable identity.
// Rules: rules/compiler/parser_recovery.md §§14–15,76.2–76.4.
func TestRecoveryAdmissionRetainedNodeShapes(t *testing.T) {
	inputs := map[string]any{
		"expression":                   &ast.InvalidExpression{},
		"pattern":                      &ast.InvalidPattern{},
		"statement":                    &ast.InvalidStatement{},
		"declaration":                  &ast.InvalidDeclaration{},
		"member":                       &ast.InvalidMember{},
		"type":                         &ast.TypeReference{Invalid: true},
		"nested generic type":          &ast.TypeReference{Name: "Result", TypeArgs: []*ast.TypeReference{{Invalid: true}}},
		"enum member":                  &ast.EnumValue{Invalid: true},
		"handler":                      &ast.TryHandler{Invalid: true},
		"match arm":                    &ast.MatchArm{Invalid: true},
		"match pattern":                &ast.MatchPattern{Invalid: true},
		"setter":                       &ast.PropertySetter{Invalid: true},
		"collection":                   &ast.CollectionLiteral{Invalid: true},
		"set":                          &ast.SetLiteral{Invalid: true},
		"struct field":                 &ast.StructLiteral{InvalidItems: []*ast.InvalidExpression{{}}},
		"C alias":                      &ast.CAliasDeclaration{Invalid: true},
		"test":                         &ast.TestDeclaration{Invalid: true},
		"hardware":                     &ast.HardwareDeclaration{Invalid: true},
		"requirement":                  &ast.ExecutionRequirementClause{Invalid: true},
		"missing parameter identity":   &ast.Parameter{},
		"missing declaration identity": &ast.FunctionDeclaration{},
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			a := NewAnalyzer()
			if !a.recoveryInvalid(input, true) {
				t.Fatalf("admitted %T", input)
			}
		})
	}
	body := &ast.BlockStatement{Statements: []ast.Statement{&ast.InvalidStatement{}}}
	fn := &ast.FunctionDeclaration{Name: &ast.Identifier{Value: "Stable"}, Body: body}
	a := NewAnalyzer()
	if a.recoveryInvalid(fn, false) || !a.recoveryInvalid(fn, true) {
		t.Fatal("body recovery contaminated the stable header")
	}
	lambda := &ast.LambdaExpression{Body: body}
	if !a.recoveryInvalid(lambda, true) || !a.recoveryInvalid(&ast.LetStatement{Value: lambda}, false) {
		t.Fatal("an invalid lambda creation was allowed to consume captures")
	}
}

// Both inference entrances must publish only ErrorType on original invalid
// syntax pointers. Even an earlier unsafe/borrow/call operand must not acquire
// semantic facts before an invalid later operand is noticed.
// Rules: rules/compiler/parser_recovery.md §§15,76.2(2),76.4.
func TestRecoveryAdmissionInferenceHasNoEffects(t *testing.T) {
	for _, contextual := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "contextual"}[contextual], func(t *testing.T) {
			p := parser.New(lexer.New("module main\nfn Work() void { discard unsafe Unknown(ref missing, +) }\n"))
			program := p.ParseProgram()
			if len(p.Errors()) == 0 {
				t.Fatal("fixture did not exercise recovery")
			}
			fn := program.Statements[1].(*ast.FunctionDeclaration)
			expression := fn.Body.Statements[0].(*ast.DiscardStatement).Value
			a := NewAnalyzer()
			var typ Type
			if contextual {
				typ, _ = a.inferExpressionWithExpected(expression, Type{Kind: IntType})
			} else {
				typ, _ = a.inferExpression(expression)
			}
			if typ.Kind != InvalidType || len(a.errors) != 0 {
				t.Fatal(typ, a.errors)
			}
			if len(a.unsafeSites) != 0 || len(a.borrows) != 0 || len(a.moveSources) != 0 ||
				len(a.resolvedTransferPlans) != 0 || len(a.resolvedReferencePlans) != 0 || len(a.allocationOperationPlans) != 0 {
				t.Fatal("invalid operation published authority, ownership or allocation facts")
			}
			if a.callGraph != nil && (len(a.callGraph.sites) != 0 || len(a.callGraph.effects) != 0 || len(a.callGraph.arenaEffects) != 0) {
				t.Fatal("invalid operation published call/effect evidence")
			}
			_ = astwalk.Inspect(expression, func(node any) error {
				if child, ok := node.(ast.Expression); ok && a.recoveryInvalid(child, true) {
					if childType, known := a.expressionTypes[child]; !known || childType.Kind != InvalidType {
						t.Fatalf("missing ErrorType on %T", child)
					}
					if _, valid := a.ResolvedTypeOf(child); valid {
						t.Fatalf("ErrorType published as a valid type for %T", child)
					}
				}
				return nil
			})
		})
	}
}

// Canonical parser-owned migration errors are reported once; invalid storage
// syntax supplies neither constrained storage nor ownership responsibility.
// The Sema fallback for unattributed AST inputs is tested in analyzer_test.go.
// Rules: rules/compiler/parser_recovery.md §§76.2,76.4,82.2.
func TestRecoveryAdmissionStorageContractDiagnosticIsNotDuplicated(t *testing.T) {
	p := parser.New(lexer.New("module main\nlet mut bad: string unique := \"tag\"\nlet mut values: int[3] unique := [1, 2, 3]\n"))
	program := p.ParseProgram()
	if len(p.Errors()) != 2 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal("duplicated parser-owned diagnostics", errors)
	}
	for _, name := range []string{"bad", "values"} {
		if symbol, exists := a.symbols.lookup(name); !exists || symbol.Type.Kind != InvalidType {
			t.Fatal("invalid storage became a normal symbol", name, symbol)
		}
	}
}
