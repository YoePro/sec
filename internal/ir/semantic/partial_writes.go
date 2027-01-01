package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// tracedPlace is one step of a destination path whose Place was formed, with
// the index that selected an array element.
// Rules: rules/types/contracts.md — § 17.1(5).
type tracedPlace struct {
	place, index builtValue
	// indexed marks an array element; every value identity is a valid one.
	indexed, signed bool
}

// partialWrite is a partial write whose destination and new value are known
// and whose checks are being built.
// Rules: rules/types/contracts.md — §§ 17.1(5)-(6).
type partialWrite struct {
	stmt  *ast.AssignmentStatement
	value builtValue
	trace map[ast.Expression]tracedPlace
}

// child is the step of the destination path directly below step; a nil step is
// the receiver around a field named without `self.`.
// Rules: rules/types/contracts.md — § 17.1(2).
func (w partialWrite) child(step ast.Expression) ast.Expression {
	for current := w.stmt.Target; current != nil; {
		var base ast.Expression
		switch path := current.(type) {
		case *ast.IndexExpression:
			base = path.Left
		case *ast.MemberExpression:
			base = path.Object
		}
		if base == step {
			return current
		}
		current = base
	}
	return nil
}

// tracePlace remembers the Place of a step while a partial write forms its
// destination, so its checks read the same storage without evaluating a step
// again.
// Rules: rules/types/contracts.md — § 17.1(5).
func (fb *functionBuilder) tracePlace(step ast.Expression, traced tracedPlace) {
	if fb.placeTrace == nil {
		return
	}
	if earlier, known := fb.placeTrace[step]; known && !traced.indexed {
		traced.index, traced.indexed, traced.signed = earlier.index, earlier.indexed, earlier.signed
	}
	fb.placeTrace[step] = traced
}

// pathThroughConstrained reports a destination inside a value whose type has
// contracts. Such a value is written through its Place: rebuilding the whole
// value would have to construct the constrained type again.
// Rules: rules/types/contracts.md — §§ 17.1(2), 17.1(6).
func (fb *functionBuilder) pathThroughConstrained(target ast.Expression) bool {
	for {
		switch step := fb.pathStep(target).(type) {
		case *ast.IndexExpression:
			target = step.Left
		case *ast.MemberExpression:
			target = step.Object
		default:
			return false
		}
		typ, _ := fb.owner.analyzer.ResolvedTypeOf(target)
		if typ.Kind == sema.ReferenceType && typ.Element != nil {
			typ = *typ.Element
		}
		if len(typ.Contracts) != 0 {
			return true
		}
	}
}

// partialWriteChecks says where a failed check of a partial write goes: to the
// failure point of its try, or to the ContractFailure panic.
// Rules: rules/types/contracts.md — § 17.1(3).
type partialWriteChecks struct {
	check     *ast.CallExpression
	point     sema.TryFailurePoint
	protected bool
}

// buildPartialWrite lowers an assignment to a part of constrained values: the
// destination Place, the right side, the contracts of every enclosing value
// from the inside out against the state the write would leave, and then the
// write. Nothing is stored on a failed check.
// Rules: rules/types/contracts.md — §§ 17.1, 17.3;
// rules/foundations/operators.md — "Assignment evaluation order", "Compound assignment".
func (fb *functionBuilder) buildPartialWrite(stmt *ast.AssignmentStatement, plan sema.ResolvedPartialWrite, checks partialWriteChecks) error {
	if fb.owner.maxPackage < referenceLoweringPackage {
		return fb.unsupported("write to a part of "+plan.Containers[0].Type.Name+" without Places", stmt.Token)
	}
	for _, container := range plan.Containers {
		if container.Unavailable != "" {
			return fb.unsupported("checked write to a part: "+container.Unavailable, stmt.Token)
		}
	}
	previous := fb.placeTrace
	fb.placeTrace = map[ast.Expression]tracedPlace{}
	trace := fb.placeTrace
	var place builtValue
	var err error
	if fb.throughDynamicElement(stmt.Target) {
		place, err = fb.elementChainPlace(stmt.Target)
	} else {
		place, _, err = fb.elementPathPlace(stmt.Target, nil)
	}
	fb.placeTrace = previous
	if err != nil {
		return err
	}
	fb.placeTrace = nil
	defer func() { fb.placeTrace = previous }()
	destination, _ := fb.owner.module.Types.Lookup(place.typ)
	if !destination.Mutable {
		return fmt.Errorf("partial write through a read-only Place")
	}
	if !package14TrivialValue(fb.owner.module, destination.Element) {
		return fb.unsupported("checked write of an owned part of "+plan.Containers[0].Type.Name, stmt.Token)
	}
	loc := location(stmt.Token)
	var value builtValue
	if stmt.Operator == "=" || stmt.Operator == "<-" {
		value, err = fb.buildExpr(stmt.Value, destination.Element)
	} else {
		resolved, ok := fb.owner.analyzer.ResolvedCompoundAssignmentOf(stmt)
		if !ok {
			return fb.unsupported("compound assignment "+stmt.Operator, stmt.Token)
		}
		current := fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, destination.Element)
		value, err = fb.buildCompoundValue(stmt, resolved, current)
	}
	if err != nil {
		return err
	}
	write := partialWrite{stmt: stmt, value: value, trace: trace}
	for _, container := range plan.Containers {
		for _, predicate := range container.Predicates {
			violation := fb.newBlock()
			switch predicate.Kind {
			case "Unique":
				err = fb.buildUniqueElementCheck(write, container, predicate, violation)
			case "In":
				err = fb.buildMembershipPartCheck(write, container, predicate, violation)
			default:
				err = fb.unsupported(predicate.Kind+" contract check of a partial write", stmt.Token)
			}
			if err != nil {
				return err
			}
			if err := fb.finishContractPredicate(checks.check, predicate, violation, checks.point, checks.protected, loc); err != nil {
				return err
			}
		}
	}
	fb.emit(Operation{Kind: OpPlaceWrite, Operands: []ValueID{place.id, value.id}, Location: loc})
	return nil
}

// lowerPartialTry lowers a try assignment to a part of constrained values. The
// checks of every enclosing value share the channel Sema selected with the
// failure of a compound operator, or of the checked conversion on the right.
// Rules: rules/types/contracts.md — §§ 12(2)-(3), 17.1(3); rules/errors/errorhandling.md — §§ 15, 23.
func (fb *functionBuilder) lowerPartialTry(stmt *ast.TryAssignmentStatement, fact sema.ResolvedTryAssignment) (bool, error) {
	plan, partial := fb.owner.analyzer.ResolvedPartialWriteOf(stmt.Assignment)
	if !partial {
		return false, nil
	}
	if fact.Kind == sema.ResolvedTryAssignmentHandled && !lowerableTryPlan(fact.HandlerPlan) {
		return true, fb.unsupported("non-exhaustive constrained assignment handler plan", stmt.Token)
	}
	router := &failureRouter{points: map[ast.Expression]sema.TryFailurePoint{}, routed: map[ast.Expression]bool{},
		contracts: map[ast.Expression]sema.TryFailurePoint{}, routedContracts: map[ast.Expression]bool{}, temporaryBase: len(fb.temporaries)}
	checks := partialWriteChecks{protected: true}
	switch fact.ErrorType.Name {
	case "ContractError":
		checks.check = &ast.CallExpression{Token: stmt.Assignment.Token}
		checks.point = sema.TryFailurePoint{Kind: sema.TryFailureContract, ErrorType: fact.ErrorType, Expression: checks.check, Token: stmt.Token}
		router.points[checks.check], router.contracts[checks.check] = checks.point, checks.point
		router.update = stmt.Assignment
	case "ConversionError":
		call, _, converted := fb.checkedNamedConversionOf(stmt.Assignment)
		if !converted {
			return true, fb.unsupported("checked conversion of a partial write without its plan", stmt.Token)
		}
		for _, point := range fact.Failures {
			if point.Expression != ast.Expression(call) {
				return true, fb.unsupported("checked named try assignment with a "+string(point.Kind)+" failure outside its conversion", point.Token)
			}
			router.points[call] = point
		}
		checks.check, checks.point = call, router.points[call]
		if checks.point.ErrorType.Name != fact.ErrorType.Name {
			return true, fb.unsupported("checked conversion of a partial write without its failure point", stmt.Token)
		}
	default:
		return true, fb.unsupported("partial write with the error channel "+sema.TypeDisplayName(fact.ErrorType), stmt.Token)
	}
	previous := fb.failures
	fb.failures = router
	err := fb.buildPartialWrite(stmt.Assignment, plan, checks)
	fb.failures = previous
	if err != nil {
		return true, err
	}
	if len(router.targets) != 1 {
		return true, fb.unsupported("partial write whose checks do not share one error channel", stmt.Token)
	}
	channel, err := fb.owner.internType(fact.ErrorType)
	if err != nil {
		return true, err
	}
	return true, fb.finishRoutedAssignment(stmt, fact, router, channel)
}

// buildUniqueElementCheck compares the element a write would leave with every
// other element of its unique array, in index order and with the element's own
// equality, and branches to violation at the first equal one. The elements are
// read from their storage one at a time; the array is never copied.
// Rules: rules/types/contracts.md — §§ 9(8), 17.1(4), 17.1(6).
func (fb *functionBuilder) buildUniqueElementCheck(write partialWrite, container sema.ResolvedPartialContainer, predicate sema.ResolvedContractPredicate, violation *Block) error {
	element, known := write.trace[container.Part]
	if !known || !element.indexed {
		return fb.unsupported("unique contract over a part without its element Place", write.stmt.Token)
	}
	if predicate.Equality == nil {
		return fb.unsupported("unique contract without represented direct-element semantic equality", write.stmt.Token)
	}
	loc := location(write.stmt.Token)
	return fb.eachElement(write, container.Container, element, func(existing, _ builtValue, same ValueID, advance *Block) error {
		other := fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{same}, Successors: []BranchTarget{{Block: advance.ID}, {Block: other.ID}}, Location: loc})
		fb.current = other
		if err := fb.compareWithCandidate(write, *predicate.Equality, existing, container.Part, BranchTarget{Block: advance.ID}); err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: violation.ID}}, Location: loc})
		return nil
	})
}

// eachElement visits every element Place of the array at step array, in index
// order. visit gets the element, its position, whether it is the written one, and the block
// that goes on to the next; it ends its own block. The bounds test that ends
// the loop is the guard of each element, so no visit can fail.
// Rules: rules/types/contracts.md — § 17.1(6); rules/collections/collections.md — § 8.3.
func (fb *functionBuilder) eachElement(write partialWrite, array ast.Expression, written tracedPlace, visit func(element, position builtValue, same ValueID, advance *Block) error) error {
	traced, known := write.trace[array]
	storage := traced.place
	if !known {
		return fb.unsupported("checked write to an element without the Place of its array", write.stmt.Token)
	}
	loc := location(write.stmt.Token)
	boolean, err := fb.boolType()
	if err != nil {
		return err
	}
	// The position counts in a type that holds the length of the array.
	index, signed := written.index, written.signed
	if typ, _ := fb.owner.module.Types.Lookup(index.typ); !typ.TargetSize && typ.BitWidth < 64 && typ.BitWidth != uint16(fb.owner.module.PointerWidthBits) {
		intType, err := fb.owner.internType(sema.Type{Name: "int", Kind: sema.IntType})
		if err != nil {
			return err
		}
		index, signed = fb.widenOperand(index, intType, loc), true
	}
	constant := func(number int64) builtValue {
		return fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(number), Location: loc}, index.typ)
	}
	zero, one := constant(0), constant(1)
	head, body, advance, done := fb.newBlock(), fb.newBlock(), fb.newBlock(), fb.newBlock()
	position := fb.newValue(index.typ, OwnershipImmediate, loc)
	head.Parameters = []Value{position}
	current := builtValue{id: position.ID, typ: index.typ}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: head.ID, Arguments: []ValueID{zero.id}}}, Location: loc})
	fb.current = head
	guard := fb.result(Operation{Kind: OpPlaceArrayIndexInBounds, Operands: []ValueID{storage.id, current.id}, ArrayIndexSigned: signed, Location: loc}, boolean)
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: body.ID}, {Block: done.ID}}, Location: loc})
	fb.current = body
	element := fb.placeResult(Operation{Kind: OpPlaceArrayElement, Operands: []ValueID{storage.id, current.id}, ArrayIndexSigned: signed,
		ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: guard.id, Location: loc}, written.place.typ)
	same := fb.forCompare(IntegerCompareEQ, current, index, boolean, loc)
	if err := visit(element, current, same.id, advance); err != nil {
		return err
	}
	fb.current = advance
	next, err := fb.forAdd(current, one, index.typ, loc)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: head.ID, Arguments: []ValueID{next.id}}}, Location: loc})
	fb.current = done
	return nil
}

// compareWithCandidate compares the value at place other with the value step
// would hold after the write: the stored parts as they are, and the written
// one from the new value. An unequal part leaves through unequal; the equal
// path continues in the current block.
// Rules: rules/types/contracts.md — §§ 9(8), 17.1(2), 17.1(6); rules/foundations/operators.md — § 51(5).
func (fb *functionBuilder) compareWithCandidate(write partialWrite, part sema.ResolvedStructEqualityField, other builtValue, step ast.Expression, unequal BranchTarget) error {
	boolean, err := fb.boolType()
	if err != nil {
		return err
	}
	loc := location(write.stmt.Token)
	source := &ast.InfixExpression{Token: write.stmt.Token, Operator: "=="}
	read := func(place builtValue) builtValue {
		typ, _ := fb.owner.module.Types.Lookup(place.typ)
		return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, typ.Element)
	}
	if step == write.stmt.Target {
		return fb.comparePart(part, read(other), write.value, unequal, boolean, source)
	}
	if part.Nested == nil {
		return fb.unsupported("checked write below a value without derived equality", write.stmt.Token)
	}
	child := write.child(step)
	switch below := child.(type) {
	case *ast.MemberExpression:
		written, resolved := fb.owner.analyzer.ResolvedStructMemberOf(below)
		traced, known := write.trace[step]
		stored := traced.place
		if !resolved || !known {
			break
		}
		for _, field := range part.Nested.Fields {
			fieldType, err := fb.owner.internType(field.Type)
			if err != nil {
				return err
			}
			project := func(base builtValue) builtValue {
				typ, _ := fb.owner.module.Types.Lookup(base.typ)
				placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fieldType, Mutable: typ.Mutable})
				return fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{base.id}, StructField: StructFieldID(field.Index), Location: loc}, placeType)
			}
			if field.Index == int(written.FieldID) {
				err = fb.compareWithCandidate(write, field, project(other), child, unequal)
			} else {
				err = fb.comparePart(field, read(project(other)), read(project(stored)), unequal, boolean, source)
			}
			if err != nil {
				return err
			}
		}
		return nil
	case *ast.IndexExpression:
		written := write.trace[child]
		if part.Nested.Element == nil || !written.indexed {
			break
		}
		return fb.eachElement(write, step, written, func(stored, position builtValue, same ValueID, advance *Block) error {
			positionType, _ := fb.owner.module.Types.Lookup(position.typ)
			signed := positionType.Kind == TypeInt
			typ, _ := fb.owner.module.Types.Lookup(other.typ)
			placed, _ := fb.owner.module.Types.Lookup(stored.typ)
			guard := fb.result(Operation{Kind: OpPlaceArrayIndexInBounds, Operands: []ValueID{other.id, position.id}, ArrayIndexSigned: signed, Location: loc}, boolean)
			inside := fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: inside.ID}, unequal}, Location: loc})
			fb.current = inside
			element := fb.placeResult(Operation{Kind: OpPlaceArrayElement, Operands: []ValueID{other.id, position.id}, ArrayIndexSigned: signed,
				ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: guard.id, Location: loc},
				fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: placed.Element, Mutable: typ.Mutable}))
			changed, unchanged := fb.newBlock(), fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{same}, Successors: []BranchTarget{{Block: changed.ID}, {Block: unchanged.ID}}, Location: loc})
			fb.current = changed
			if err := fb.compareWithCandidate(write, *part.Nested.Element, element, child, unequal); err != nil {
				return err
			}
			fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: advance.ID}}, Location: loc})
			fb.current = unchanged
			if err := fb.comparePart(*part.Nested.Element, read(element), read(stored), unequal, boolean, source); err != nil {
				return err
			}
			fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: advance.ID}}, Location: loc})
			return nil
		})
	}
	return fb.unsupported("checked write below this part of a constrained value", write.stmt.Token)
}
