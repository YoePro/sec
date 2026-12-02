package main

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// ownerToolingHover presents the compiler-known Owner surface at a member
// name: Arena.NewOwner/PrepareOwner/AbandonPrepared from Sema's producer fact
// (selected initializer, result and failure channel, receiver authority and
// the ArenaDomain storage dependency or proof), and Owner.Borrow, BorrowMut,
// Commit and Take from the resolved compiler-known call. It reads Sema facts
// only and never re-resolves a call.
//
// Rules:
//   - rules/memory/owner.md — §§5, 6(2), 6(6), 6(9), 9, 10(3)
//   - rules/tooling/lsp.md — "Hover"
func ownerToolingHover(text string, program *ast.Program, analyzer *sema.Analyzer, token lexer.Token) (hoverResult, bool) {
	call := ownerMemberCallAt(program, token)
	if call == nil {
		return hoverResult{}, false
	}
	var lines []string
	if production, ok := analyzer.ResolvedOwnerProductionOf(call); ok {
		lines = ownerProductionHoverLines(analyzer, call, production)
	} else if resolved, ok := analyzer.ResolvedCallTarget(call); ok && strings.HasPrefix(resolved.Function.CompilerKnownID, "CKM-OWNER-") {
		lines = ownerMemberHoverLines(resolved.Function)
	}
	if len(lines) == 0 {
		return hoverResult{}, false
	}
	return hoverResult{Contents: markupContent{Kind: "markdown", Value: strings.Join(lines, "\n\n")}, Range: tokenRange(text, token)}, true
}

// ownerMemberCallAt finds the call whose member name is the hovered token.
func ownerMemberCallAt(program *ast.Program, token lexer.Token) *ast.CallExpression {
	var found *ast.CallExpression
	ast.Visit(program, func(node any) bool {
		if found != nil {
			return false
		}
		call, ok := node.(*ast.CallExpression)
		if !ok {
			return true
		}
		if member, isMember := call.Callee.(*ast.MemberExpression); isMember && member.Property != nil && sameSourceToken(member.Property.Token, token) {
			found = call
			return false
		}
		return true
	})
	return found
}

func ownerProductionHoverLines(analyzer *sema.Analyzer, call *ast.CallExpression, production sema.ResolvedOwnerProduction) []string {
	payload := lspTypeName(production.Payload)
	result, _ := analyzer.ResolvedTypeOf(call)
	switch production.Kind {
	case sema.OwnerProductionNew:
		lines := []string{"```sec\nfn NewOwner[" + payload + "](...) " + lspTypeName(result) + "\n```", "Direct construction of one `" + payload + "` in final Arena storage; publishes exactly one Owner on success."}
		if production.Construction != nil && !production.Construction.Implicit {
			lines = append(lines, "Selected initializer: `"+ownerInitializerSignature(production.Construction.Initializer)+"`")
		} else {
			lines = append(lines, "Selected initializer: implicit default of `"+payload+"`")
		}
		if production.InitializerError != nil {
			lines = append(lines, "Failure: `Allocation(AllocationError)` before initialization begins; `Initialization("+lspTypeName(*production.InitializerError)+")` when the initializer fails")
		} else {
			lines = append(lines, "Failure: `AllocationError` before initialization begins; the selected initialization is infallible")
		}
		return append(lines, "Receiver: exclusive mutable borrow of `"+production.Owner+"` for the whole invocation",
			"Storage: the Owner depends on the ArenaDomain of `"+production.Owner+"`; Reset or Release is rejected while it is live")
	case sema.OwnerProductionPrepare:
		return []string{"```sec\nfn PrepareOwner[" + payload + "]() " + lspTypeName(result) + "\n```",
			"Reserves storage for one `" + payload + "` without initializing or consuming a value; a failed preparation leaves existing values owned.",
			"Receiver: exclusive mutable borrow of `" + production.Owner + "` for this call only; the token holds no controller loan",
			"Storage: the PreparedOwner depends on the ArenaDomain of `" + production.Owner + "` until it is committed, abandoned or destroyed"}
	case sema.OwnerProductionAbandon:
		return []string{"```sec\nfn AbandonPrepared[" + payload + "](-> prepared: PreparedOwner[" + payload + "]) void\n```",
			"Terminates one unused reservation without initializing or destroying a `" + payload + "`.",
			"Receiver: exclusive mutable borrow of `" + production.Owner + "`",
			"Domain proof: the reservation was proven to come from the ArenaDomain of `" + production.Owner + "`"}
	}
	return nil
}

func ownerMemberHoverLines(function sema.Function) []string {
	signature := ownerInitializerSignature(function)
	switch function.CompilerKnownID {
	case "CKM-OWNER-BORROW":
		return []string{"```sec\n" + signature + "\n```", "Borrows the owned value: a shared receiver borrow whose reference has the Owner as its origin. It grants no ownership or storage reclamation."}
	case "CKM-OWNER-BORROW-MUT":
		return []string{"```sec\n" + signature + "\n```", "Exclusively borrows the owned value: needs a mutable receiver; the reference has the Owner as its origin. It grants no ownership or storage reclamation."}
	case "CKM-OWNER-COMMIT":
		return []string{"```sec\nstatic " + signature + "\n```", "Consumes a prepared reservation and an initialized value and issues one Owner, infallibly, without allocating or calling init."}
	case "CKM-OWNER-TAKE":
		return []string{"```sec\nstatic " + signature + "\n```", "Consumes the Owner and returns its value with its destruction obligation, without allocating."}
	}
	return nil
}

// ownerInitializerSignature renders a callable's Sec signature with its
// parameter passing modes.
func ownerInitializerSignature(function sema.Function) string {
	parameters := make([]string, 0, len(function.Parameters))
	for _, parameter := range function.Parameters {
		prefix := ""
		switch {
		case parameter.Consuming:
			prefix = "-> "
		case parameter.MutableRef:
			prefix = "ref mut "
		case parameter.Ref:
			prefix = "ref "
		}
		parameters = append(parameters, prefix+parameter.Name+": "+lspTypeName(parameter.Type))
	}
	name := function.Name
	if function.Initializer {
		name = "init"
	}
	signature := "fn " + name + "(" + strings.Join(parameters, ", ") + ")"
	if function.Initializer {
		return strings.TrimPrefix(signature, "fn ")
	}
	return signature + " " + lspTypeName(function.ReturnType)
}

// arenaOwnerCompletionItems offers the Owner integration members of an Arena
// receiver (arena.md § 133). Rules: rules/memory/owner.md — §9.2.
func arenaOwnerCompletionItems() []completionItem {
	return []completionItem{
		{Label: "NewOwner", Kind: 2, Detail: "fn NewOwner[T](...) Result[Owner[T], ...]", Documentation: "Constructs one T in final Arena storage through T's selected initializer."},
		{Label: "PrepareOwner", Kind: 2, Detail: "fn PrepareOwner[T]() Result[PreparedOwner[T], AllocationError]", Documentation: "Reserves storage for one T without initializing or consuming a value."},
		{Label: "AbandonPrepared", Kind: 2, Detail: "fn AbandonPrepared[T](-> prepared: PreparedOwner[T]) void", Documentation: "Terminates one unused reservation from this same Arena."},
	}
}
