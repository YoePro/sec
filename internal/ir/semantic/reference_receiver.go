package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// Instance-method receivers (P15-47). From package 15 an instance method with
// a shared or mutable receiver lowers with an explicit first parameter `self`
// of type ref Target or ref mut Target carrying Sema's receiver facts
// (semantic_ir.md § 60(3)). Field reads and writes through `self.f` or an
// implicit field name dereference that parameter and project the field
// Place; a call passes the receiver argument Sema resolved: an implicit borrow
// of an owned receiver Place, a reference holder passed shared or reborrowed,
// or the caller's own `self`. Ordinary methods cannot consume whole self
// (functions.md §22). Generic method bodies use the same receiver path after
// their demanded owner and method substitutions are fixed.
//
// Rules:
//   - rules/declarations/impl.md — § 8 "self", § 11 "Methods"
//   - rules/compiler/semantic_ir.md — §§ 60(3), 61(4)
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 59-60

// instanceMethodLowerable reports an instance method Semantic IR builds:
// package 15, a borrowed (not consuming) receiver and no generic parameters of
// its own; a method of a generic implementation is built per specialization.
func (b *builder) instanceMethodLowerable(function sema.Function) bool {
	return b.maxPackage >= referenceLoweringPackage && !function.Static && function.ImplTarget != "" &&
		len(function.GenericParameters) == 0
}

// addReceiverParameter adds the explicit `self` reference parameter.
func (fb *functionBuilder) addReceiverParameter(function sema.Function, decl *ast.FunctionDeclaration) error {
	facts, ok := fb.owner.analyzer.ReceiverReferenceFactsOf(function)
	if !ok || !facts.Checkable() {
		return fb.unsupported("instance method receiver without resolved reference facts", decl.Token)
	}
	target, err := fb.owner.internType(facts.Referent)
	if err != nil {
		return locateUnsupportedType(err, decl.Token)
	}
	ownership := OwnershipSharedReference
	if function.ReceiverMutable {
		ownership = OwnershipMutableReference
	}
	referenceType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: target, Mutable: function.ReceiverMutable})
	metadata := referenceMetadataOf(facts)
	value := fb.newValue(referenceType, ownership, location(decl.Token))
	fb.fn.Parameters = append(fb.fn.Parameters, Parameter{Name: "self", Value: value, Location: location(decl.Token), Reference: metadata})
	fb.recordReference(value.ID, metadata)
	fb.receiver = builtValue{id: value.ID, typ: referenceType}
	return nil
}

// receiverFieldPath resolves expr as a path of stored fields beneath the
// receiver: an implicit field name, or `self` followed by member steps.
func (fb *functionBuilder) receiverFieldPath(expr ast.Expression) ([]sema.ResolvedStructMemberPlan, []ast.Expression, bool, bool) {
	if fb.receiver.typ == 0 && fb.initializer == nil {
		return nil, nil, false, false
	}
	var steps []*ast.MemberExpression
	current := expr
	for {
		member, ok := current.(*ast.MemberExpression)
		if !ok {
			break
		}
		steps = append([]*ast.MemberExpression{member}, steps...)
		current = member.Object
	}
	identifier, ok := current.(*ast.Identifier)
	if !ok {
		return nil, nil, false, false
	}
	use, ok := fb.owner.analyzer.ResolvedImplicitReceiverOf(identifier)
	if !ok {
		return nil, nil, false, false
	}
	var plans []sema.ResolvedStructMemberPlan
	var tokens []ast.Expression
	if !use.Self {
		plans = append(plans, use.Field)
		tokens = append(tokens, identifier)
	}
	for _, step := range steps {
		plan, ok := fb.owner.analyzer.ResolvedStructMemberOf(step)
		if !ok || plan.Kind != sema.MemberStoredField {
			return nil, nil, true, false
		}
		plans = append(plans, plan)
		tokens = append(tokens, step)
	}
	return plans, tokens, true, len(plans) > 0
}

// receiverPlace dereferences the receiver once under its validity policy and
// projects the stored-field path.
// isReceiverSelf reports a bare `self` naming the enclosing method's receiver.
func (fb *functionBuilder) isReceiverSelf(expr ast.Expression) bool {
	identifier, ok := expr.(*ast.Identifier)
	if !ok || fb.receiver.typ == 0 && fb.initializer == nil {
		return false
	}
	use, isReceiver := fb.owner.analyzer.ResolvedImplicitReceiverOf(identifier)
	return isReceiver && use.Self
}

// receiverRootPlace dereferences the receiver reference once (validating a
// dynamic-epoch receiver) and returns the receiver's whole Place.
func (fb *functionBuilder) receiverRootPlace(loc Location) (builtValue, bool, error) {
	if fb.initializer != nil {
		place, err := fb.initializerSelf(loc)
		return place, true, err
	}
	if fb.receiver.typ == 0 {
		return builtValue{}, false, fmt.Errorf("self outside an instance method")
	}
	metadata := fb.references[fb.receiver.id]
	refType, _ := fb.owner.module.Types.Lookup(fb.receiver.typ)
	guard, err := fb.validateReference(fb.receiver, metadata, loc)
	if err != nil {
		return builtValue{}, false, err
	}
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: refType.Element, Mutable: refType.Mutable})
	return fb.placeResult(Operation{Kind: OpReferenceDerefPlace, Operands: []ValueID{fb.receiver.id}, Reference: metadata, ReferenceGuard: guard, Location: loc}, placeType), refType.Mutable, nil
}

func (fb *functionBuilder) receiverPlace(plans []sema.ResolvedStructMemberPlan, steps []ast.Expression) (builtValue, bool, error) {
	if fb.initializer != nil {
		return fb.initializerPlace(plans, steps)
	}
	metadata := fb.references[fb.receiver.id]
	refType, _ := fb.owner.module.Types.Lookup(fb.receiver.typ)
	loc := locationFromExpression(steps[0])
	guard, err := fb.validateReference(fb.receiver, metadata, loc)
	if err != nil {
		return builtValue{}, false, err
	}
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: refType.Element, Mutable: refType.Mutable})
	place := fb.placeResult(Operation{Kind: OpReferenceDerefPlace, Operands: []ValueID{fb.receiver.id}, Reference: metadata, ReferenceGuard: guard, Location: loc}, placeType)
	for index, plan := range plans {
		fieldType, err := fb.owner.internType(plan.MemberType)
		if err != nil {
			return builtValue{}, false, err
		}
		fieldPlace := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fieldType, Mutable: refType.Mutable})
		place = fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{place.id}, StructField: StructFieldID(plan.FieldID), Location: locationFromExpression(steps[index])}, fieldPlace)
	}
	return place, refType.Mutable, nil
}

// lowerReceiverRead reads stored fields or a copy-trivial whole self through
// the resolved receiver Place; it never consumes the receiver.
// Rules: rules/declarations/functions.md §22; rules/memory/copy_move.md §18;
// rules/compiler/semantic_ir.md §§60(3),61(4); rules/mlir/packages/sec-mlir-dialect_package15.md §§59–60.
func (fb *functionBuilder) lowerReceiverRead(expr ast.Expression) (builtValue, error) {
	if registerPlans, register := fb.receiverRegisterPath(expr); register {
		if fb.hardwareReceiver() {
			return fb.lowerHardwareFieldRead(fb.receiver, registerPlans, expressionToken(expr))
		}
		return fb.lowerReceiverRegisterRead(expr, registerPlans)
	}
	plans, steps, rooted, ok := fb.receiverFieldPath(expr)
	if !rooted {
		return builtValue{}, errNotReference
	}
	if _, borrowed := fb.owner.analyzer.ResolvedReferencePlanOf(expr); borrowed {
		// An implicit call-site borrow of the receiver or a receiver field
		// is lowered from its reference plan, not read as a value.
		return builtValue{}, errNotReference
	}
	if !ok {
		if fb.isReceiverSelf(expr) {
			if fb.resolved == nil {
				return builtValue{}, fb.unsupported("whole receiver value without a resolved method", expressionToken(expr))
			}
			facts, known := fb.owner.analyzer.ReceiverReferenceFactsOf(*fb.resolved)
			if fb.initializer != nil {
				facts.Referent, known = fb.initializer.target, true
			}
			if !known || !fb.owner.concreteTriviallyCopyable(facts.Referent) {
				return builtValue{}, fb.unsupported("non-copy-trivial whole receiver value", expressionToken(expr))
			}
			// functions.md §22 / copy_move.md §18 forbid consuming ordinary self.
			// An explicit value use copies only when the referent is copy-trivial;
			// borrow creation/pass paths above retain their original reference plans.
			place, _, err := fb.receiverRootPlace(locationFromExpression(expr))
			if err != nil {
				return builtValue{}, err
			}
			typ, _ := fb.owner.module.Types.Lookup(place.typ)
			return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: locationFromExpression(expr)}, typ.Element), nil
		}
		if member, isMember := expr.(*ast.MemberExpression); isMember && member.Property != nil {
			site := member.Property.Token
			if _, known := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column); known {
				// self.Len or self.field.SizeOf observes a value: its own
				// lowering reads the receiver path once.
				return builtValue{}, errNotReference
			}
		}
		return builtValue{}, fb.unsupported("receiver used through a non-field member", expressionToken(expr))
	}
	if !fb.owner.concreteTriviallyCopyable(plans[len(plans)-1].MemberType) {
		if plan, planned := fb.owner.analyzer.ResolvedTransferPlanOf(expr); planned && fieldMoveLowerable(plan) && fb.owner.lowersOwnership() {
			moved, _, err := fb.moveReceiverField(expr)
			return moved, err
		}
		return builtValue{}, fb.unsupported("non-copy-trivial read of a receiver field", expressionToken(expr))
	}
	place, _, err := fb.receiverPlace(plans, steps)
	if err != nil {
		return builtValue{}, err
	}
	placeType, _ := fb.owner.module.Types.Lookup(place.typ)
	return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: locationFromExpression(expr)}, placeType.Element), nil
}

// lowerReceiverWrite stores to a stored field of a mutable receiver: the
// destination Place first, then the source (operators.md "Assignment
// evaluation order").
func (fb *functionBuilder) lowerReceiverWrite(stmt *ast.AssignmentStatement) (bool, error) {
	if registerPlans, register := fb.receiverRegisterPath(stmt.Target); register {
		if fb.hardwareReceiver() {
			return true, fb.lowerHardwareFieldWrite(fb.receiver, stmt, registerPlans)
		}
		return true, fb.lowerReceiverRegisterWrite(stmt, registerPlans)
	}
	plans, steps, rooted, ok := fb.receiverFieldPath(stmt.Target)
	if !rooted {
		return false, nil
	}
	if ok && stmt.Operator != "=" && stmt.Operator != "<-" {
		// `self.f += v` reads and writes the field's one Place.
		if handled, err := fb.assignThroughPlace(stmt, nil); handled {
			return true, err
		}
	}
	// `self.f <- v` replaces the field like `self.f = v` with an explicit move.
	if !ok || stmt.Operator != "=" && stmt.Operator != "<-" {
		return true, fb.unsupported("receiver write other than a plain field assignment", stmt.Token)
	}
	if fb.initializer != nil && len(plans) == 1 {
		if field := fb.initializer.fields[plans[0].FieldID]; field.cleanup {
			return true, fb.assignInitializerField(stmt, field)
		}
	}
	leaf := plans[len(plans)-1].MemberType
	owned := !fb.owner.concreteTriviallyDestructible(leaf)
	if owned && fb.owner.maxPackage < ownershipLoweringPackage {
		return true, fb.unsupported("non-trivial replacement of a receiver field", stmt.Token)
	}
	place, mutable, err := fb.receiverPlace(plans, steps)
	if err != nil {
		return true, err
	}
	if !mutable {
		return true, fb.unsupported("write through a shared receiver", stmt.Token)
	}
	placeType, _ := fb.owner.module.Types.Lookup(place.typ)
	value, err := fb.buildExpr(stmt.Value, placeType.Element)
	if err != nil {
		return true, err
	}
	if owned {
		// A field moved out in this body is empty and takes the new value.
		if previous, known := fb.owner.analyzer.ResolvedOwnedFieldAssignmentOf(stmt); known {
			switch previous {
			case sema.CleanupPreviousUnavailable:
				fb.emit(Operation{Kind: OpOwnInitializePlace, Operands: []ValueID{place.id, value.id}, Ownership: &OwnershipFacts{}, Location: location(stmt.Token)})
				return true, nil
			case sema.CleanupPreviousAvailable:
			default:
				return true, fb.unsupported("P17 "+string(previous)+" owned receiver field assignment", stmt.Token)
			}
		}
		// The field of a valid `ref mut self` otherwise holds a value, so
		// it is replaced: the old value is destroyed by its plan and
		// the new one stays under the caller's ownership of the referent
		// (destruction.md § 13; package17 § 64).
		concrete := fb.owner.concreteType(leaf)
		planID, err := fb.owner.importDestructionPlans(sema.ResolveDestructionPlans(concrete), concrete)
		if err != nil {
			return true, err
		}
		fb.emit(Operation{Kind: OpOwnReplacePlace, Operands: []ValueID{place.id, value.id}, Ownership: &OwnershipFacts{DestructionPlan: planID}, Location: location(stmt.Token)})
		return true, nil
	}
	fb.emit(Operation{Kind: OpPlaceWrite, Operands: []ValueID{place.id, value.id}, Location: location(stmt.Token)})
	return true, nil
}

// buildReceiverArgument produces the receiver argument of an instance-method
// call from Sema's resolved receiver plan or pass, or from the caller's own
// `self`.
func (fb *functionBuilder) buildReceiverArgument(call *ast.CallExpression, callee sema.Function) (builtValue, ArgumentAction, error) {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok {
		// A bare method name inside a method calls it on the implicit self.
		_, action, err := fb.receiverReferenceType(callee, call.Token)
		if err != nil {
			return builtValue{}, "", err
		}
		value, err := fb.passReceiver(call, callee.ReceiverMutable, location(call.Token))
		return value, action, err
	}
	return fb.buildReceiverObject(call, member.Object, callee)
}

// receiverReferenceType is the reference type and argument action with which
// an instance method receives its receiver.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 47-48, 59.
func (fb *functionBuilder) receiverReferenceType(callee sema.Function, token lexer.Token) (TypeID, ArgumentAction, error) {
	target, ok := fb.owner.analyzer.ReceiverReferenceFactsOf(callee)
	if !ok {
		return 0, "", fb.unsupported("instance method call without receiver facts", token)
	}
	// The facts belong to the method template; a method of a generic
	// implementation receives the instance its call selected.
	referent := target.Referent
	if len(callee.GenericSubstitution) != 0 {
		referent = fb.owner.substituteTemplateType(referent, callee.GenericSubstitution)
	}
	element, err := fb.owner.internType(referent)
	if err != nil {
		return 0, "", err
	}
	referenceType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: element, Mutable: callee.ReceiverMutable})
	action := ArgumentSharedReference
	if callee.ReceiverMutable {
		action = ArgumentMutableReference
	}
	return referenceType, action, nil
}

// buildReceiverObject passes an explicit receiver object: the enclosing
// method's own self, or the object borrowed or passed by Sema's receiver
// reference plan (also an interpolation hole formatted by a user ToString).
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 47-48, 59;
// rules/foundations/operators.md — § 29.4(2).
func (fb *functionBuilder) buildReceiverObject(site ast.Expression, object ast.Expression, callee sema.Function) (builtValue, ArgumentAction, error) {
	referenceType, action, err := fb.receiverReferenceType(callee, expressionToken(object))
	if err != nil {
		return builtValue{}, "", err
	}
	if identifier, isIdentifier := object.(*ast.Identifier); isIdentifier {
		if use, isReceiver := fb.owner.analyzer.ResolvedImplicitReceiverOf(identifier); isReceiver && use.Self {
			value, err := fb.passReceiver(site, callee.ReceiverMutable, location(identifier.Token))
			return value, action, err
		}
	}
	value, err := fb.buildCallReference(object, referenceType)
	if err != nil {
		return builtValue{}, "", err
	}
	if value.typ != referenceType {
		return builtValue{}, "", fb.unsupported("receiver argument without a resolved borrow or reference pass", expressionToken(object))
	}
	return value, action, nil
}

// passReceiver passes the enclosing method's own receiver to another
// instance method: copied when shared, reborrowed when the callee needs a
// mutable receiver or the caller's receiver is mutable.
func (fb *functionBuilder) passReceiver(site ast.Expression, mutable bool, loc Location) (builtValue, error) {
	if fb.initializer != nil {
		return fb.borrowInitializerSelf(mutable, loc)
	}
	if fb.receiver.typ == 0 {
		return builtValue{}, fmt.Errorf("self outside an instance method")
	}
	metadata := fb.references[fb.receiver.id]
	sourceType, _ := fb.owner.module.Types.Lookup(fb.receiver.typ)
	if mutable && !sourceType.Mutable {
		return builtValue{}, &UnsupportedFeatureError{Feature: "mutable method call on a shared receiver", Package: fb.owner.maxPackage, Location: loc}
	}
	if !sourceType.Mutable {
		copied := *metadata
		copied.SourceBorrow = copied.Borrow
		value := fb.newValue(fb.receiver.typ, OwnershipSharedReference, loc)
		fb.emit(Operation{Kind: OpReferenceCopyShared, Operands: []ValueID{fb.receiver.id}, Results: []Value{value}, Reference: &copied, Location: loc})
		fb.recordReference(value.ID, &copied)
		return builtValue{id: value.ID, typ: fb.receiver.typ}, nil
	}
	// A mutable receiver is never copied: it is reborrowed for the call with
	// the fresh identity Sema resolved, mutable or shared as the callee needs
	// (package15.md §§ 47-48, 60).
	// The reborrow is keyed by the call or property operation that passes it.
	facts, ok := fb.owner.analyzer.ResolvedPropertyReceiverReborrowOf(site)
	if !ok || !facts.Checkable() {
		return builtValue{}, &UnsupportedFeatureError{Feature: "reborrow of a mutable receiver without resolved reborrow facts", Package: fb.owner.maxPackage, Location: loc}
	}
	derived := referenceMetadataOf(facts)
	derived.SourceBorrow = metadata.Borrow
	if len(derived.OriginStorages) == 0 {
		derived.OriginStorages = append([]uint32(nil), metadata.OriginStorages...)
	}
	if derived.Borrow == derived.SourceBorrow || derived.Validity != metadata.Validity {
		return builtValue{}, &UnsupportedFeatureError{Feature: "receiver reborrow without a distinct borrow identity or with a different validity policy", Package: fb.owner.maxPackage, Location: loc}
	}
	kind, ownership := OpReferenceReborrowShared, OwnershipSharedReference
	if mutable {
		kind, ownership = OpReferenceReborrowMutable, OwnershipMutableReference
	}
	referenceType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: sourceType.Element, Mutable: mutable})
	value := fb.newValue(referenceType, ownership, loc)
	fb.emit(Operation{Kind: kind, Operands: []ValueID{fb.receiver.id}, Results: []Value{value}, Reference: derived, Location: loc})
	fb.recordReference(value.ID, derived)
	return builtValue{id: value.ID, typ: referenceType}, nil
}
