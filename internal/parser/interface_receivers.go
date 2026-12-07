package parser

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// parseConsumingInterfaceReceiver retains an invalid whole-self requirement
// without adding it to the valid interface method set. Parsing its signature
// preserves following members and permits consuming ordinary parameters/types.
// Rules: rules/declarations/interfaces.md — §3.3;
// rules/memory/ownership.md — Whole-self consumption;
// rules/compiler/parser_recovery.md — Invalid AST nodes.
// Recovery audit: Missing fn returns nil to the interface requirement owner and becomes
// InvalidMember. A recognized prohibited consuming signature is already represented by
// InvalidMember.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,25,28,30,38,42–46.
func (p *Parser) parseConsumingInterfaceReceiver() *ast.InvalidMember {
	defer p.withRecoveryContext(RecoveryContextInterface)()
	start := p.curToken
	message := "interface methods cannot consume the complete receiver; use fn or mut fn, with -> on ordinary parameters when needed"
	p.addDiagnostic(diagnostics.ParserConsumingInterfaceReceiver, start, nil, nil, "%s", message)
	if !p.expectPeek(lexer.FN) {
		return nil
	}
	p.parseFunctionSignature(true)
	return &ast.InvalidMember{Token: start, Message: message, Recovery: &ast.RecoveryInfo{
		DiagnosticID: diagnostics.ParserConsumingInterfaceReceiver, Message: message,
		Start: start, End: p.curToken, Reported: true,
	}}
}
