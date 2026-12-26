package parser

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// `in` after a complete contract argument starts a membership contract, while
// a delimited argument keeps the membership operator.
// Rules: rules/foundations/grammar.md — §§ 17(1), 17(3); rules/types/contracts.md — § 7.
func TestMembershipContractFollowsContractArguments(t *testing.T) {
	for _, source := range []string{
		"type A decimal scale 2 in [1.00, 2.00]",
		"type A decimal scale (1 + 1) in [1.00]",
		"type A decimal scale Pick(1 in [1, 2]) in [1.00]",
		"type A int range 0..10 in [1, 3]",
		"type A int multipleOf 2 in [2, 4]",
		"type A string maxLen 3 in [\"a\"]",
		"type A int range 0..Limits[0] in [1, 3] default 3",
	} {
		p := New(lexer.New(source + "\n"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatalf("%s: %v", source, p.Errors())
		}
		list, ok := program.Statements[0].(*ast.TypeDeclStatement).Contract.(*ast.ContractList)
		if !ok || len(list.Contracts) != 2 {
			t.Fatalf("%s: contracts = %#v", source, program.Statements[0].(*ast.TypeDeclStatement).Contract)
		}
		if _, ok := list.Contracts[1].(*ast.MembershipContract); !ok {
			t.Fatalf("%s: second contract = %T", source, list.Contracts[1])
		}
	}
	// An ordinary expression after the declaration still has the operator.
	p := New(lexer.New("type A int range 0..10\nlet known := 1 in [1, 2]\n"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 || len(program.Statements) != 2 {
		t.Fatalf("membership operator: %d statements, %v", len(program.Statements), p.Errors())
	}
}
