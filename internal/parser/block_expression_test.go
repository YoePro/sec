package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

func parseBlockExpressionSource(t *testing.T, body string) (*Parser, *ast.Program) {
	t.Helper()
	p := New(lexer.New("module main\n\nfn F(input: int) int {\n" + body + "\n    return 0\n}\n\nfn After() void {\n}\n"))
	return p, p.ParseProgram()
}

func blockExpressionsOf(program *ast.Program) []*ast.BlockExpression {
	var blocks []*ast.BlockExpression
	ast.Visit(program, func(node any) bool {
		if block, ok := node.(*ast.BlockExpression); ok {
			blocks = append(blocks, block)
		}
		return true
	})
	return blocks
}

// MD-157 block expressions: statement braces in an expression position and
// `unsafe {` in an expression position parse as BlockExpression with ordinary
// postfix/infix continuation; returns directly in the body (also inside
// nested statement blocks) target the block's opening brace while returns in
// nested lambdas and nested block expressions keep their own boundaries; set
// literals, statement blocks, unsafe statements and direct unsafe calls are
// unchanged (MD-157 B01, B23-B28, B30-B34).
//
// Rules:
//   - rules/foundations/grammar.md — §§ 67A(1)–(4), 64, 72A
func TestBlockExpressionParsing(t *testing.T) {
	p, program := parseBlockExpressionSource(t, `    let a := { return 1 }
    let b := {
        let scaled := input * 2
        if scaled > 4 {
            return scaled
        }
        return scaled + 1
    } + 3
    let c := unsafe {
        return 4
    }
    let d := { 1, 2 }
    let e := {
        let g := fn() int { return 9 }
        let inner := { return 5 }
        return g() + inner
    }
    unsafe {
        discard input
    }
    discard a + b + c + e
    discard d`)
	checkParserErrors(t, p)
	blocks := blockExpressionsOf(program)
	if len(blocks) != 5 {
		t.Fatalf("block expressions = %d, want 5", len(blocks))
	}
	if blocks[2].Unsafe.Type == "" || blocks[2].Token.Lexeme != "unsafe" {
		t.Errorf("unsafe block expression lost its marker: %+v", blocks[2])
	}
	targets := map[string]int{}
	ast.Visit(program, func(node any) bool {
		if ret, ok := node.(*ast.ReturnStatement); ok {
			key := "callable"
			if ret.BlockTarget.Type != "" {
				key = ret.BlockTarget.Lexeme + "@" + string(rune('0'+ret.BlockTarget.Line%10))
			}
			targets[key]++
		}
		return true
	})
	// Returns: a(1), b(2), c(1), lambda(1, callable boundary), inner(1),
	// e(1), function return(1).
	blockReturns, callableReturns := 0, targets["callable"]
	for key, count := range targets {
		if key != "callable" {
			blockReturns += count
		}
	}
	if blockReturns != 6 || callableReturns != 2 {
		t.Fatalf("return targets = %v", targets)
	}
	for _, block := range blocks {
		if block.Body == nil || block.Body.EndToken.Type != lexer.RBRACE {
			t.Errorf("block expression %s lost its closing brace", block.String())
		}
	}
	sets := 0
	ast.Visit(program, func(node any) bool {
		if _, ok := node.(*ast.SetLiteral); ok {
			sets++
		}
		return true
	})
	if sets != 1 {
		t.Fatalf("set literals = %d, want 1", sets)
	}
}

// An unclosed block expression gets one focused diagnostic and recovery keeps
// the following declaration (MD-157 B54).
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(3)
//   - rules/compiler/parser_recovery.md — "Bounded damage"
func TestBlockExpressionRecovery(t *testing.T) {
	p := New(lexer.New("module main\n\nfn F() int {\n    let a := {\n        let x := 1\n        return x\n\nfn After() void {\n}\n"))
	program := p.ParseProgram()
	errors := strings.Join(p.Errors(), "\n")
	if errors == "" {
		t.Fatal("unclosed block expression was accepted")
	}
	after := false
	for _, statement := range program.Statements {
		if fn, ok := statement.(*ast.FunctionDeclaration); ok && fn.Name.Value == "After" {
			after = true
		}
	}
	if !after {
		t.Fatalf("recovery consumed the following declaration; errors:\n%s", errors)
	}
}
