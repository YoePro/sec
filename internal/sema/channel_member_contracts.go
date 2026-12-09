package sema

import "fmt"

// channelMemberContracts projects the existing endpoint-call contracts into
// the shared member registry for hover, completion and ordinary navigation.
// Calls still pass through inferChannelCall's arity, move and lifetime checks.
// Rules: rules/concurrency/channels.md — §§9–10,16–17,24–25;
// rules/concurrency/select.md — §§54,58–59.
func channelMemberContracts(receiver Type) []CompilerKnownMember {
	receiver = dereferenceType(receiver)
	if !isSenderType(receiver) && !isReceiverType(receiver) {
		return nil
	}
	message := receiver.TypeArgs[0]
	result := func(name string) Type {
		typ := builtinType(name)
		typ.TypeArgs = []Type{message}
		if len(typ.GenericParameters) == 1 {
			typ = substituteGenericType(typ, map[string]Type{typ.GenericParameters[0]: message})
			typ.GenericParameters = nil
		}
		return typ
	}
	member := func(id, name string, ret Type, parameters string, documentation string) CompilerKnownMember {
		contract := CompilerKnownMember{ID: id, Name: name, Kind: CompilerKnownMethod, Result: ret, Receiver: receiver.Name, Category: CompilerKnownOperation,
			Signature: fmt.Sprintf("fn %s(%s) %s", name, parameters, typeDisplayName(ret)), Documentation: documentation, Rule: "rules/concurrency/channels.md; rules/concurrency/select.md §§58–59"}
		if IsSelectableMember(receiver, name) {
			contract.Effects = []EffectKind{EffectMayBlock}
		}
		return contract
	}
	void := builtinType("void")
	if isReceiverType(receiver) {
		return []CompilerKnownMember{
			member("CKM-CHANNEL-RECEIVE", "Receive", result("Option"), "", "Waits for a message or channel closure; returns the ordinary Option payload."),
			member("CKM-CHANNEL-TRY-RECEIVE", "TryReceive", result("ChannelTryReceiveResult"), "", "Nonblocking observation. Not a selectable primitive wait."),
			member("CKM-CHANNEL-RECEIVER-DISCARD", "Discard", void, "", "Discards pending messages according to the receiver contract; not a selectable wait."),
			member("CKM-CHANNEL-RECEIVER-CLOSE", "Close", void, "", "Consumes an owned receiver endpoint; a borrowed reference cannot close it."),
		}
	}
	return []CompilerKnownMember{
		member("CKM-CHANNEL-SEND", "Send", result("ChannelSendResult"), "message: "+typeDisplayName(message), "Waits to send. The ordinary overload also accepts a message-lifetime duration as its second argument."),
		member("CKM-CHANNEL-SEND-REVOCABLE", "SendRevocable", result("ChannelRevocableSendResult"), "message: "+typeDisplayName(message), "Waits to send a revocable message. The ordinary overload also accepts a message-lifetime duration as its second argument."),
		member("CKM-CHANNEL-TRY-SEND", "TrySend", result("ChannelTrySendResult"), "message: "+typeDisplayName(message), "Nonblocking send attempt. Not a selectable primitive wait."),
		member("CKM-CHANNEL-SENDER-SHARE", "Share", compilerKnownOption(receiver), "", "Creates an additional sender capability when the channel permits it; does not consume this sender."),
		member("CKM-CHANNEL-SENDER-CLOSE", "Close", void, "", "Consumes an owned sender endpoint; a borrowed reference cannot close it."),
	}
}

// builtinChannelRevocableSendResultType preserves the exact accepted ticket
// versus pre-commit Closed(T) result; closure never fabricates a ticket.
// Rules: rules/concurrency/channels.md — §12; rules/concurrency/select.md — §58(1).
func builtinChannelRevocableSendResultType() Type {
	payload := Type{Name: "T", Kind: GenericType}
	ticket := messageTicketType(payload)
	return Type{Name: "ChannelRevocableSendResult", Kind: UnionType, Intrinsic: true,
		GenericParameters: []string{"T"}, UnionVariants: []UnionVariant{{Name: "Accepted", Payload: &ticket}, {Name: "Closed", Payload: &payload}}}
}
