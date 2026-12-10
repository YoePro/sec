package sema

import "sec/internal/ast"

// inferChannelCall validates endpoint ownership/arguments and publishes the
// shared ordinary member contract without changing conditional select effects.
// Rules: rules/concurrency/channels.md — §§16–17,24–25; rules/concurrency/select.md — §§54,58–59.
func (a *Analyzer) inferChannelCall(expr *ast.CallExpression) (Type, expressionValue, bool) {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return Type{}, expressionValue{}, false
	}
	receiverType, ok := a.compilerKnownReceiverType(member.Object)
	if !ok {
		return Type{}, expressionValue{}, false
	}
	// A channel endpoint reached through `ref`/`ref mut` uses the same
	// members; only Close consumes the endpoint and needs an owned one.
	throughReference := receiverType.Kind == ReferenceType
	receiverType = dereferenceType(receiverType)
	if contract, found := compilerKnownMember(receiverType, member.Property.Value, false); found {
		a.compilerKnownMemberFacts[sourceTokenLocation(member.Property.Token)] = contract
	}
	if throughReference && member.Property.Value == "Close" && (isSenderType(receiverType) || isReceiverType(receiverType)) {
		a.addErrorAtTokenWithMetadata(member.Property.Token, "",
			"Close consumes the channel endpoint, which a reference does not own; close the owning binding.",
			"%s.Close requires an owned %s, got a reference", visibilityBaseName(receiverType.Name), typeDisplayName(receiverType))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if isSenderType(receiverType) {
		return a.inferSenderCall(expr, member, receiverType)
	}
	if isReceiverType(receiverType) {
		return a.inferReceiverCall(expr, member, receiverType)
	}
	return Type{}, expressionValue{}, false
}

// inferSenderCall preserves send-result families, message transfer and optional
// lifetime checks; a revocable send yields Accepted(ticket) or Closed(message).
// Rules: rules/concurrency/channels.md — §§9–10,12,16,24; rules/concurrency/select.md — §58.
func (a *Analyzer) inferSenderCall(expr *ast.CallExpression, member *ast.MemberExpression, receiverType Type) (Type, expressionValue, bool) {
	messageType := receiverType.TypeArgs[0]
	switch member.Property.Value {
	case "Share":
		if !a.checkCompilerKnownCallArity(expr, "Sender.Share", 0, 0) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		// channels.md § 24(2)-(5): Some is a new sender capability; None
		// means MaxSenders is reached. Share never consumes the original.
		return compilerKnownOption(senderType(messageType)), expressionValue{Display: expr.String()}, true
	case "Send":
		if !a.checkCompilerKnownCallArity(expr, "Sender.Send", 1, 2) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.recordBlockingOperation("Sender.Send", member.Property.Token)
		messageArgType := a.inferChannelMessage(expr.Arguments[0], messageType)
		if a.checkMutexGuardEscape(expr.Arguments[0], messageArgType, member.Property.Token, "channel send", EscapeDestinationAggregate) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if messageArgType.Kind != InvalidType && !a.canInitialize(messageType, messageArgType, expr.Arguments[0]) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "Sender.Send message must be %s, got %s", typeDisplayName(messageType), typeDisplayName(messageArgType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if len(expr.Arguments) == 2 {
			lifetimeType, _ := a.inferExpression(expr.Arguments[1])
			if lifetimeType.Kind != InvalidType && !isNumericType(lifetimeType) {
				a.addErrorAtToken(expressionToken(expr.Arguments[1]), "Sender.Send message lifetime must be duration-compatible numeric value, got %s", typeDisplayName(lifetimeType))
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
			}
		}
		a.completeConcurrentOwnership(expr, selectCommitMove, expr.Arguments[0], member.Property.Token)
		return a.intrinsicGenericType("ChannelSendResult", messageType), expressionValue{Display: expr.String()}, true
	case "SendRevocable":
		if !a.checkCompilerKnownCallArity(expr, "Sender.SendRevocable", 1, 2) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.recordBlockingOperation("Sender.SendRevocable", member.Property.Token)
		messageArgType := a.inferChannelMessage(expr.Arguments[0], messageType)
		if a.checkMutexGuardEscape(expr.Arguments[0], messageArgType, member.Property.Token, "channel send", EscapeDestinationAggregate) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if messageArgType.Kind != InvalidType && !a.canInitialize(messageType, messageArgType, expr.Arguments[0]) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "Sender.SendRevocable message must be %s, got %s", typeDisplayName(messageType), typeDisplayName(messageArgType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if len(expr.Arguments) == 2 {
			lifetimeType, _ := a.inferExpression(expr.Arguments[1])
			if lifetimeType.Kind != InvalidType && !isNumericType(lifetimeType) {
				a.addErrorAtToken(expressionToken(expr.Arguments[1]), "Sender.SendRevocable message lifetime must be duration-compatible numeric value, got %s", typeDisplayName(lifetimeType))
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
			}
		}
		a.completeConcurrentOwnership(expr, selectCommitMove, expr.Arguments[0], member.Property.Token)
		return a.intrinsicGenericType("ChannelRevocableSendResult", messageType), expressionValue{Display: expr.String()}, true
	case "TrySend":
		if !a.checkCompilerKnownCallArity(expr, "Sender.TrySend", 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		messageArgType := a.inferChannelMessage(expr.Arguments[0], messageType)
		if a.checkMutexGuardEscape(expr.Arguments[0], messageArgType, member.Property.Token, "channel send", EscapeDestinationAggregate) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if messageArgType.Kind != InvalidType && !a.canInitialize(messageType, messageArgType, expr.Arguments[0]) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "Sender.TrySend message must be %s, got %s", typeDisplayName(messageType), typeDisplayName(messageArgType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.markMoveSource(expr.Arguments[0])
		// channels.md § 10: TrySend reports WouldBlock(T) as well as Closed(T).
		return a.intrinsicGenericType("ChannelTrySendResult", messageType), expressionValue{Display: expr.String()}, true
	case "Revoke":
		// rules/concurrency/channels.md §§18,30: the ticket owns revoke.
		a.addErrorAtTokenWithMetadata(member.Property.Token, "",
			"Call ticket.Revoke() on the owning MessageTicket[T]; the originating Sender is not required.",
			"Sender.Revoke is not part of the channel API; use MessageTicket.Revoke()")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	case "Close":
		if !a.checkCompilerKnownCallArity(expr, "Sender.Close", 0, 0) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.markMoveSource(member.Object)
		return Type{Name: "void", Kind: VoidType}, expressionValue{Display: expr.String()}, true
	default:
		return Type{}, expressionValue{}, false
	}
}

// inferReceiverCall records waiting Receive and non-waiting TryReceive while
// preserving owning Close and the channel's exact result families. Select
// readiness preparation defers the wait through recordBlockingOperation.
// Rules: rules/concurrency/channels.md — §§17,25;
// rules/concurrency/select.md — §54; rules/concurrency/blocking.md — §6.
func (a *Analyzer) inferReceiverCall(expr *ast.CallExpression, member *ast.MemberExpression, receiverType Type) (Type, expressionValue, bool) {
	messageType := receiverType.TypeArgs[0]
	switch member.Property.Value {
	case "Receive":
		if !a.checkCompilerKnownCallArity(expr, "Receiver.Receive", 0, 0) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.recordBlockingOperation("Receiver.Receive", member.Property.Token)
		return a.intrinsicGenericType("Option", messageType), expressionValue{Display: expr.String()}, true
	case "TryReceive":
		if !a.checkCompilerKnownCallArity(expr, "Receiver.TryReceive", 0, 0) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.intrinsicGenericType("ChannelTryReceiveResult", messageType), expressionValue{Display: expr.String()}, true
	case "Discard":
		if !a.checkCompilerKnownCallArity(expr, "Receiver.Discard", 0, 0) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return Type{Name: "void", Kind: VoidType}, expressionValue{Display: expr.String()}, true
	case "Close":
		if !a.checkCompilerKnownCallArity(expr, "Receiver.Close", 0, 0) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.markMoveSource(member.Object)
		return Type{Name: "void", Kind: VoidType}, expressionValue{Display: expr.String()}, true
	default:
		return Type{}, expressionValue{}, false
	}
}
