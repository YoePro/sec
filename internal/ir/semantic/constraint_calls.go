package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// constraintCall makes a call through a generic parameter's interface
// constraint a direct call of the method the concrete argument implements the
// requirement with. Nothing about the interface survives at run time.
//
// Rules:
//   - rules/compiler/monomorphization.md — §§ 5.3, 10.2–10.3
//   - rules/compiler/generics_lowering.md — §§ 3–4
func (fb *functionBuilder) constraintCall(call *ast.CallExpression, resolved *sema.ResolvedCall) error {
	required := resolved.Function
	argument, substituted := fb.owner.substitution[required.ImplTarget]
	if !substituted || required.CompilerKnownID != "" {
		return nil
	}
	if _, body := fb.owner.analyzer.ReceiverReferenceFactsOf(required); body {
		return nil
	}
	required.Parameters = append([]sema.FunctionParameter(nil), required.Parameters...)
	for index := range required.Parameters {
		required.Parameters[index].Type = fb.owner.substituteTemplateType(required.Parameters[index].Type, fb.owner.substitution)
	}
	required.ReturnType = fb.owner.substituteTemplateType(required.ReturnType, fb.owner.substitution)
	method, found := fb.owner.analyzer.ConstraintMethodOf(argument, required)
	if !found {
		return fb.unsupported("constraint call without a statically known implementation", call.Token)
	}
	resolved.Function = method
	return nil
}

// constraintReceiver passes the receiver the template borrowed for the
// requirement: a `ref mut` borrow is lent on as shared when the implementing
// method only reads.
// Rules: rules/declarations/interfaces.md — § 6; rules/memory/borrowing.md — § 11.3.
func (fb *functionBuilder) constraintReceiver(call *ast.CallExpression, callee sema.Function, borrowedMutable bool) (builtValue, ArgumentAction, error) {
	if callee.ReceiverMutable || !borrowedMutable {
		return fb.buildReceiverArgument(call, callee)
	}
	mutable := callee
	mutable.ReceiverMutable = true
	receiver, _, err := fb.buildReceiverArgument(call, mutable)
	if err != nil {
		return builtValue{}, "", err
	}
	metadata, known := fb.valueReference(receiver.id)
	source, reference := referenceType(fb.owner.module.Types, receiver.typ)
	if !known || !reference {
		return builtValue{}, "", fb.unsupported("receiver argument without a resolved borrow or reference pass", call.Token)
	}
	loc := location(call.Token)
	if metadata.Validity == ReferenceDynamicEpoch {
		return fb.boundReference(receiver.id, receiver, metadata, source.Element, false, loc), ArgumentSharedReference, nil
	}
	shared := *metadata
	fb.callBorrows++
	shared.Borrow = firstCallBorrow + fb.callBorrows
	shared.Lifetime = shared.Borrow
	shared.SourceBorrow = metadata.Borrow
	sharedType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: source.Element})
	value := fb.newValue(sharedType, OwnershipSharedReference, loc)
	fb.emit(Operation{Kind: OpReferenceReborrowShared, Operands: []ValueID{receiver.id}, Results: []Value{value}, Reference: &shared, Location: loc})
	fb.recordReference(value.ID, &shared)
	return builtValue{id: value.ID, typ: sharedType}, ArgumentSharedReference, nil
}
