package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// selectDefersBlockingOperation identifies the candidate's own wait site.
// Operand calls, including contextually typed calls that bypass inferExpression,
// keep their ordinary effects. Timeout expressions are never primitive waits.
// Rules: rules/concurrency/select.md — §§7(2–7),42(1–4);
// rules/concurrency/blocking.md — §§3(3),7(1–4).
func (a *Analyzer) selectDefersBlockingOperation(source lexer.Token) bool {
	var wait lexer.Token
	switch candidate := a.selectOperation.(type) {
	case *ast.AwaitExpression:
		wait = candidate.Token
	case *ast.CallExpression:
		member, ok := candidate.Callee.(*ast.MemberExpression)
		if !ok || member.Property == nil {
			return false
		}
		receiver, ok := a.compilerKnownReceiverType(member.Object)
		if !ok || !IsSelectableMember(receiver, member.Property.Value) {
			return false
		}
		wait = member.Property.Token
	default:
		return false
	}
	return sourceTokenLocation(wait) == sourceTokenLocation(source)
}

// selectableOperationType resolves eligible wait operations and preserves the
// explicit prohibition on synthesizing observer completion waits.
// Rules: rules/concurrency/select.md — selectable operations;
// rules/concurrency/threads.md — §43(1–4).
func (a *Analyzer) selectableOperationType(expr ast.Expression) (Type, bool) {
	switch expr := expr.(type) {
	case *ast.AwaitExpression:
		typ, _ := a.inferExpression(expr)
		return typ, true
	case *ast.CallExpression:
		member, ok := expr.Callee.(*ast.MemberExpression)
		if !ok || member.Property == nil {
			a.inferExpression(expr)
			return Type{Kind: InvalidType}, false
		}
		receiverType, ok := a.compilerKnownReceiverType(member.Object)
		receiverType = dereferenceType(receiverType)
		if !ok {
			// Ordinary call validation prepares a projected receiver exactly once.
			// Its resulting type fact then determines primitive eligibility.
			typ, _ := a.inferExpression(expr)
			receiverType, resolved := a.compilerKnownReceiverType(member.Object)
			if resolved && IsSelectableMember(receiverType, member.Property.Value) {
				return typ, true
			}
			return Type{Kind: InvalidType}, false
		}
		if isThreadObserverType(receiverType) {
			a.reportThreadObserverWait(member.Property.Token)
			return Type{Kind: InvalidType}, true
		}
		if IsSelectableMember(receiverType, member.Property.Value) {
			typ, _ := a.inferExpression(expr)
			return typ, true
		}
		a.inferExpression(expr)
		return Type{Kind: InvalidType}, false
	default:
		typ, _ := a.inferExpression(expr)
		if isThreadObserverType(typ) {
			a.reportThreadObserverWait(expressionToken(expr))
			return Type{Kind: InvalidType}, true
		}
		return Type{Kind: InvalidType}, false
	}
}

// IsSelectableMember exposes the same canonical receiver/operation contract to
// select analysis and tooling. It never authorizes a user-defined lookalike or
// infers waiting from a method name, and unwraps safe receiver references.
// This query covers represented compiler-known operations; unimplemented IPC
// surfaces do not become selectable by spelling alone.
// Rules: rules/concurrency/select.md — §§18–26,51,54,58–59;
// rules/concurrency/threads.md — §43(1–4).
func IsSelectableMember(receiver Type, name string) bool {
	receiver = dereferenceType(receiver)
	switch {
	case isReceiverType(receiver):
		return name == "Receive"
	case isSenderType(receiver):
		return name == "Send" || name == "SendRevocable"
	case isProcessObserverType(receiver):
		return name == "Wait"
	default:
		return false
	}
}
