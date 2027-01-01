package semantic

import (
	"math/big"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// checkToken is the source position of a contract check: a conversion call or
// the literal that builds the checked value.
// Rules: rules/types/contracts.md — §§ 5(4), 13.1.
func checkToken(at ast.Expression) lexer.Token {
	if call, ok := at.(*ast.CallExpression); ok {
		return call.Token
	}
	return expressionToken(at)
}

// buildAggregateMembership compares a struct, fixed array or payload-union
// value with each member of its list, in declaration order and with the type's
// own equality, and branches to rejected when none is equal.
// Rules: rules/types/contracts.md — §§ 5(3)–(4), 13.1; rules/foundations/operators.md — § 51(5).
func (fb *functionBuilder) buildAggregateMembership(predicate sema.ResolvedContractPredicate, value builtValue, rejected *Block, token lexer.Token, loc Location) error {
	boolean, err := fb.boolType()
	if err != nil {
		return err
	}
	if predicate.Equality == nil || len(predicate.Members) == 0 {
		return fb.unsupported("membership contract without a represented equality", token)
	}
	source := &ast.InfixExpression{Token: token, Operator: "=="}
	passed := fb.newBlock()
	for _, member := range predicate.Members {
		constant, err := fb.buildResolvedDefaultPlan(predicate.Equality.Type, member, loc, true)
		if err != nil {
			return err
		}
		next := fb.newBlock()
		if err := fb.comparePart(*predicate.Equality, value, constant, BranchTarget{Block: next.ID}, boolean, source); err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: passed.ID}}, Location: loc})
		fb.current = next
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: rejected.ID}}, Location: loc})
	fb.current = passed
	return nil
}

// checkAggregateContracts runs the membership checks of a struct or union
// value, which is a type of its own in Semantic IR and not a name over a
// carrier. The value is used only where all of them passed.
// Rules: rules/types/contracts.md — §§ 5(4), 7(5), 12, 13.1; rules/declarations/unions.md — § 14.
func (fb *functionBuilder) checkAggregateContracts(at ast.Expression, plan sema.ResolvedNamedContractConversion, value builtValue, point sema.TryFailurePoint, protected bool) error {
	token := checkToken(at)
	loc := location(token)
	if plan.Unavailable != "" {
		return fb.unsupported("checked value of "+plan.TargetType.Name+": "+plan.Unavailable, token)
	}
	boolean, err := fb.boolType()
	if err != nil {
		return err
	}
	for _, predicate := range plan.Predicates {
		if namedContractPredicateProven(plan, predicate) {
			continue
		}
		if len(predicate.Members) != 0 {
			carrier, err := fb.owner.internType(plan.CarrierType)
			if err != nil {
				return err
			}
			if !package14TrivialValue(fb.owner.module, carrier) {
				return fb.unsupported("membership check of the owned value "+plan.TargetType.Name, token)
			}
			subject := value
			if subject.typ != carrier {
				subject = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, carrier)
			}
			rejected := fb.newBlock()
			if err := fb.buildAggregateMembership(predicate, subject, rejected, token, loc); err != nil {
				return err
			}
			if err := fb.finishContractPredicate(at, predicate, rejected, point, protected, loc); err != nil {
				return err
			}
			continue
		}
		if len(predicate.Variants) == 0 {
			return fb.unsupported(predicate.Kind+" contract check of "+plan.TargetType.Name, token)
		}
		passed := fb.newBlock()
		for _, variant := range predicate.Variants {
			holds := fb.result(Operation{Kind: OpUnionIsVariant, Operands: []ValueID{value.id}, UnionVariant: UnionVariantIndex(variant), Location: loc}, boolean)
			next := fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{holds.id}, Successors: []BranchTarget{{Block: passed.ID}, {Block: next.ID}}, Location: loc})
			fb.current = next
		}
		violation := fb.current
		fb.current = passed
		if err := fb.finishContractPredicate(at, predicate, violation, point, protected, loc); err != nil {
			return err
		}
	}
	return nil
}

// checkConstruction validates a struct or union value built from its parts
// before anything uses it.
// Rules: rules/types/contracts.md — §§ 5(4), 12.
func (fb *functionBuilder) checkConstruction(expr ast.Expression, value builtValue) (builtValue, error) {
	plan, constrained := fb.owner.analyzer.ResolvedConstrainedConstructionOf(expr)
	if !constrained || len(plan.Predicates) == 0 {
		return value, nil
	}
	point, protected := fb.failurePoint(expr)
	return value, fb.checkAggregateContracts(expr, plan, value, point, protected)
}

// fallibleConstruction reports a `new T(...)` of a constrained type whose init
// can fail by itself, so its try has two failure points.
// Rules: rules/types/contracts.md — § 5(4); rules/declarations/impl.md — § 16.
func (fb *functionBuilder) fallibleConstruction(expr ast.Expression) bool {
	created, ok := expr.(*ast.NewExpression)
	if !ok {
		return false
	}
	construction, known := fb.owner.analyzer.ResolvedConstructionOf(created)
	if !known || construction.ErrorType == nil {
		return false
	}
	plan, constrained := fb.owner.analyzer.ResolvedConstrainedConstructionOf(expr)
	return constrained && len(plan.Predicates) != 0
}

// checkFallibleConstruction runs the contracts over the value a successful init
// left, as the last failure point of its try.
// Rules: rules/types/contracts.md — §§ 5(4), 12(2).
func (fb *functionBuilder) checkFallibleConstruction(expr ast.Expression, value builtValue) error {
	plan, _ := fb.owner.analyzer.ResolvedConstrainedConstructionOf(expr)
	point, protected := fb.contractFailurePoint(expr)
	if !protected {
		return fb.unsupported("constrained construction without its failure point", checkToken(expr))
	}
	if err := fb.checkAggregateContracts(expr, plan, value, point, protected); err != nil {
		return err
	}
	fb.failures.routedContracts[expr] = true
	return nil
}

// validateArrayConstruction gives a fixed array built from its parts the name
// of its constrained type once every contract holds.
// Rules: rules/types/contracts.md — §§ 5(4), 9, 12.
func (fb *functionBuilder) validateArrayConstruction(expr ast.Expression, plan sema.ResolvedNamedContractConversion, value builtValue, target TypeID) (builtValue, error) {
	token := checkToken(expr)
	if reason := namedContractReadiness(fb.owner.module.Types, value.typ, plan); reason != "" {
		return builtValue{}, fb.unsupported("checked value of "+plan.TargetType.Name+": "+reason, token)
	}
	if err := fb.arrayChecksSupported(plan, token); err != nil {
		return builtValue{}, err
	}
	point, protected := fb.failurePoint(expr)
	return fb.constructValidated(expr, plan, value, value.typ, target, point, protected)
}

// arrayChecksSupported names what the run-time checks of a fixed array still
// need before they can be built.
// Rules: rules/types/contracts.md — §§ 5(3), 9(8); rules/errors/panic.md — § 21 "@noPanic".
func (fb *functionBuilder) arrayChecksSupported(plan sema.ResolvedNamedContractConversion, token lexer.Token) error {
	element := plan.CarrierType.Element
	if plan.CarrierType.Kind != sema.ArrayType || element == nil {
		return nil
	}
	for _, predicate := range plan.Predicates {
		if namedContractPredicateProven(plan, predicate) {
			continue
		}
		if predicate.Kind == "Unique" && fb.fn != nil && fb.fn.NoPanic {
			return fb.unsupported("unique contract under @noPanic requires loop index and bounds safety evidence", token)
		}
		trivial := fb.owner.copyClassificationOf(*element) == sema.CopyTrivial
		if !fb.owner.triviallyDestructible(*element) || !trivial && (predicate.Kind != "Unique" || predicate.Equality == nil) {
			return fb.unsupported(strings.ToLower(predicate.Kind)+" requires represented non-consuming element reads", token)
		}
	}
	return nil
}

// buildMembershipPartCheck compares the value a partial write would leave with
// each member of the list, part by part: the written part from the new value
// and the others from their storage. The whole value is never copied.
// Rules: rules/types/contracts.md — §§ 5(5), 17.1(2), 17.1(6).
func (fb *functionBuilder) buildMembershipPartCheck(write partialWrite, container sema.ResolvedPartialContainer, predicate sema.ResolvedContractPredicate, violation *Block) error {
	if predicate.Equality == nil || len(predicate.Members) == 0 {
		return fb.unsupported("membership contract without a represented equality", write.stmt.Token)
	}
	loc := location(write.stmt.Token)
	passed := fb.newBlock()
	for _, member := range predicate.Members {
		next := fb.newBlock()
		if err := fb.compareMember(write, *predicate.Equality, member, container.Container, BranchTarget{Block: next.ID}); err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: passed.ID}}, Location: loc})
		fb.current = next
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: violation.ID}}, Location: loc})
	fb.current = passed
	return nil
}

// compareMember compares one member with the value step would hold after the
// write. An unequal part leaves through unequal; the equal path continues in
// the current block.
// Rules: rules/types/contracts.md — §§ 5(5), 17.1(6); rules/foundations/operators.md — § 51(5).
func (fb *functionBuilder) compareMember(write partialWrite, part sema.ResolvedStructEqualityField, member sema.DefaultResolution, step ast.Expression, unequal BranchTarget) error {
	boolean, err := fb.boolType()
	if err != nil {
		return err
	}
	loc := location(write.stmt.Token)
	source := &ast.InfixExpression{Token: write.stmt.Token, Operator: "=="}
	compare := func(part sema.ResolvedStructEqualityField, member sema.DefaultResolution, value builtValue) error {
		constant, err := fb.buildResolvedDefaultPlan(part.Type, member, loc, true)
		if err != nil {
			return err
		}
		return fb.comparePart(part, value, constant, unequal, boolean, source)
	}
	if step == write.stmt.Target {
		return compare(part, member, write.value)
	}
	traced, known := write.trace[step]
	if part.Nested == nil || !known {
		return fb.unsupported("checked write below a value without its Place or derived equality", write.stmt.Token)
	}
	stored := traced.place
	storedType, _ := fb.owner.module.Types.Lookup(stored.typ)
	read := func(place builtValue) builtValue {
		typ, _ := fb.owner.module.Types.Lookup(place.typ)
		return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, typ.Element)
	}
	partPlace := func(typ sema.Type) (TypeID, error) {
		id, err := fb.owner.internType(typ)
		return fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: id, Mutable: storedType.Mutable}), err
	}
	child := write.child(step)
	if index, indexed := child.(*ast.IndexExpression); indexed {
		written := write.trace[index]
		if part.Nested.Element == nil || !written.indexed || len(member.Elements) == 0 {
			return fb.unsupported("membership of an array without its elements", write.stmt.Token)
		}
		placeType, err := partPlace(part.Nested.Element.Type)
		if err != nil {
			return err
		}
		for position, element := range member.Elements {
			at := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(int64(position)), Location: loc}, written.index.typ)
			same := fb.forCompare(IntegerCompareEQ, at, written.index, boolean, loc)
			changed, unchanged, advance := fb.newBlock(), fb.newBlock(), fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{same.id}, Successors: []BranchTarget{{Block: changed.ID}, {Block: unchanged.ID}}, Location: loc})
			fb.current = changed
			if err := fb.compareMember(write, *part.Nested.Element, element, child, unequal); err != nil {
				return err
			}
			fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: advance.ID}}, Location: loc})
			fb.current = unchanged
			place := fb.placeResult(Operation{Kind: OpPlaceArrayElement, Operands: []ValueID{stored.id, at.id}, ArrayIndexSigned: written.signed,
				ArrayCheckKind: ArrayIndexProvenSafe, ArrayProofKind: ArrayIndexProofConstant, Location: loc}, placeType)
			if err := compare(*part.Nested.Element, element, read(place)); err != nil {
				return err
			}
			fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: advance.ID}}, Location: loc})
			fb.current = advance
		}
		return nil
	}
	written, resolved := fb.writtenField(child)
	if !resolved || len(member.Fields) != len(part.Nested.Fields) {
		return fb.unsupported("checked write below this part of a constrained value", write.stmt.Token)
	}
	for position, field := range part.Nested.Fields {
		if field.Index == written {
			err = fb.compareMember(write, field, member.Fields[position].Value, child, unequal)
		} else {
			var placeType TypeID
			if placeType, err = partPlace(field.Type); err != nil {
				return err
			}
			place := fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{stored.id}, StructField: StructFieldID(field.Index), Location: loc}, placeType)
			err = compare(field, member.Fields[position].Value, read(place))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// writtenField is the field a path step selects, written with or without the
// receiver's `self.`.
// Rules: rules/declarations/impl.md — implicit `self`; rules/types/contracts.md — § 17.1(2).
func (fb *functionBuilder) writtenField(step ast.Expression) (int, bool) {
	switch step := step.(type) {
	case *ast.Identifier:
		if fb.implicitReceiverField(step) {
			use, _ := fb.owner.analyzer.ResolvedImplicitReceiverOf(step)
			return int(use.Field.FieldID), true
		}
	case *ast.MemberExpression:
		plan, ok := fb.owner.analyzer.ResolvedStructMemberOf(step)
		return int(plan.FieldID), ok
	}
	return 0, false
}

// tracedReceiverPlace projects a receiver field path one step at a time, so a
// partial write knows the Place of every value around the written part.
// Rules: rules/types/contracts.md — § 17.1(5); rules/declarations/functions.md — § 22.
func (fb *functionBuilder) tracedReceiverPlace(plans []sema.ResolvedStructMemberPlan, steps []ast.Expression) (builtValue, bool, error) {
	place, mutable, err := fb.receiverRootPlace(locationFromExpression(steps[0]))
	if err != nil {
		return builtValue{}, false, err
	}
	for index, plan := range plans {
		// A bare field name has no expression for the receiver around it.
		var around ast.Expression
		if member, ok := steps[index].(*ast.MemberExpression); ok {
			around = member.Object
		}
		fb.tracePlace(around, tracedPlace{place: place})
		fieldType, err := fb.owner.internType(plan.MemberType)
		if err != nil {
			return builtValue{}, false, err
		}
		fieldPlace := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fieldType, Mutable: mutable})
		place = fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{place.id}, StructField: StructFieldID(plan.FieldID), Location: locationFromExpression(steps[index])}, fieldPlace)
	}
	return place, mutable, nil
}
