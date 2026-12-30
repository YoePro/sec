package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// forRangeCounterBlock is how many iterations the low part of a float range's
// iteration counter holds before it carries into the high part. Both parts and
// high*block are exact in every binary format of the language, so the counter
// is the correctly rounded iteration number and never stops advancing.
const forRangeCounterBlock = "1048576.0"

// buildScalarRangeFor lowers a float or decimal range with an explicit step,
// and an integer range whose step is known only at run time or whose type has
// no wider one to measure the remaining distance in. Bounds and step are
// evaluated once, in order, and a step found to be zero panics before the
// first iteration. A float value is start + n*step for the iteration number n,
// so no rounding error accumulates from one iteration to the next. A decimal
// or integer value advances by exact checked addition, and only when a further
// value exists. A step whose sign is decided at run time selects the direction
// each time the progression advances.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 23, 24, 26, 28, 29
//   - rules/foundations/operators.md — §§ 24, 27 (float and decimal arithmetic)
//   - rules/compiler/semantic_ir.md — § 65
func (fb *functionBuilder) buildScalarRangeFor(stmt *ast.ForStatement, rangeExpr *ast.RangeExpression, plan sema.ResolvedForRangeProgression) error {
	typeID, err := fb.owner.internType(plan.Carrier)
	if err != nil {
		return err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return err
	}
	loc := location(stmt.Token)
	start, end, err := fb.rangeBounds(rangeExpr, plan, typeID, loc)
	if err != nil {
		return err
	}
	source := plan.Carrier
	if resolved, ok := fb.owner.analyzer.ResolvedTypeOf(stmt.Step); ok && resolved.Named {
		source = resolved
	}
	step, err := fb.buildReadAs(stmt.Step, source, plan.Carrier, loc)
	if err != nil {
		return err
	}
	if step.typ != typeID {
		return fb.unsupported("for range step of a different representation", stmt.StepToken)
	}
	progression := &scalarRange{fb: fb, stmt: stmt, bounds: rangeExpr, plan: plan, typ: typeID, boolType: boolType, loc: loc, start: start, end: end, step: step}
	if progression.zero, err = fb.buildResolvedDefault(plan.Carrier, sema.DefaultValueOf(plan.Carrier), loc); err != nil {
		return err
	}
	if plan.StepMayBeZero {
		if err := progression.rejectZeroStep(); err != nil {
			return err
		}
	}
	if plan.Direction == sema.RangeStepRuntime {
		descends, err := progression.operate("<", step, progression.zero)
		if err != nil {
			return err
		}
		progression.descends = descends
	}
	if plan.Carrier.Kind == sema.FloatType {
		return progression.buildFloat()
	}
	return progression.buildExact()
}

// rangeBounds evaluates the bounds of a range once, start before end, and
// reads them in the type the progression is computed in.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 23–24.
func (fb *functionBuilder) rangeBounds(rangeExpr *ast.RangeExpression, plan sema.ResolvedForRangeProgression, carrier TypeID, loc Location) (start, end builtValue, err error) {
	if start, err = fb.buildReadAs(rangeExpr.Start, plan.Type, plan.Carrier, loc); err != nil {
		return start, end, err
	}
	if end, err = fb.buildReadAs(rangeExpr.End, plan.Type, plan.Carrier, loc); err != nil {
		return start, end, err
	}
	if start.typ != carrier || end.typ != carrier {
		return start, end, fb.unsupported("for range bounds of different representation", rangeExpr.Token)
	}
	return start, end, nil
}

// rangeValue is the value an iteration yields: the computed one itself, or a
// new value of the named type of the range, checked against the contracts the
// progression does not prove.
// Rules: rules/control-flow/flowcontrol_for.md — § 24; rules/types/contracts.md — § 13.1.
func (fb *functionBuilder) rangeValue(rangeExpr *ast.RangeExpression, plan sema.ResolvedForRangeProgression, value builtValue) (builtValue, error) {
	target, err := fb.owner.internType(plan.Type)
	if err != nil || target == value.typ {
		return value, err
	}
	if plan.Contracts.Unavailable != "" {
		return builtValue{}, fb.unsupported("for range over "+plan.Type.Name+": "+plan.Contracts.Unavailable, rangeExpr.Token)
	}
	if scale, fixed := sema.FixedDecimalScaleContractOf(plan.Type); fixed && plan.Type.Kind == sema.DecimalType {
		loc := location(rangeExpr.Token)
		if value, err = fb.decimalPlaceOnGrid(value, scale.Value, "+", loc); err != nil {
			return builtValue{}, err
		}
		if len(plan.DecimalChecks) == 0 {
			return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, target), nil
		}
		return fb.emitFixedScaleContractChecks(value, value.typ, target, scale.Value, plan.DecimalChecks, nil, nil, loc)
	}
	return fb.constructValidated(&ast.CallExpression{Token: rangeExpr.Token}, plan.Contracts, value, value.typ, target, sema.TryFailurePoint{}, false)
}

// scalarRange holds the once-evaluated parts of a computed range.
type scalarRange struct {
	fb                     *functionBuilder
	stmt                   *ast.ForStatement
	bounds                 *ast.RangeExpression
	plan                   sema.ResolvedForRangeProgression
	typ, boolType          TypeID
	loc                    Location
	start, end, step, zero builtValue
	// descends is the direction found at run time, when the plan leaves it open.
	descends builtValue
}

// inside is the comparison of a value with end that keeps it in the range, and
// beyond that of the remaining distance with the step that leaves a next value.
// Rules: rules/control-flow/flowcontrol_for.md — § 29.
func (r *scalarRange) inside(ascending bool) (inside, beyond string) {
	inside, beyond = "<=", ">="
	if !ascending {
		inside, beyond = ">=", "<="
	}
	if r.bounds.Exclusive {
		return inside[:1], beyond[:1]
	}
	return inside, beyond
}

// rejectZeroStep ends the program when the step is zero: no progression has
// it, and the loop would not end.
// Rules: rules/control-flow/flowcontrol_for.md — § 26;
// rules/errors/panic.md — BoundsFailure.
func (r *scalarRange) rejectZeroStep() error {
	fb, loc := r.fb, location(r.stmt.StepToken)
	isZero, err := r.operate("==", r.step, r.zero)
	if err != nil {
		return err
	}
	failure, run := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{isZero.id}, Successors: []BranchTarget{{Block: failure.ID}, {Block: run.ID}}, Location: loc})
	fb.current = failure
	fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "range-step", Location: loc})
	fb.current = run
	return nil
}

// directed builds what depends on the direction of the progression: once when
// it is known, and otherwise for both, of which the running program takes one.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 26, 29.
func (r *scalarRange) directed(build func(ascending bool) error) error {
	if r.plan.Direction != sema.RangeStepRuntime {
		return build(r.plan.Direction == sema.RangeStepAscending)
	}
	fb := r.fb
	down, up, run := fb.newBlock(), fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{r.descends.id}, Successors: []BranchTarget{{Block: down.ID}, {Block: up.ID}}, Location: r.loc})
	for _, direction := range []struct {
		block     *Block
		ascending bool
	}{{down, false}, {up, true}} {
		fb.current = direction.block
		if err := build(direction.ascending); err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: run.ID}}, Location: r.loc})
	}
	fb.current = run
	return nil
}

// load and store access the compiler's own storage of the progression.
// Rules: rules/compiler/semantic_ir.md — § 65.
func (r *scalarRange) load(storage StorageID, typ TypeID) builtValue {
	return r.fb.result(Operation{Kind: OpStorageLoad, Storage: storage, Location: r.loc}, typ)
}

// store writes one loop value to its storage.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 24, 29.
func (r *scalarRange) store(storage StorageID, value builtValue) {
	r.fb.emit(Operation{Kind: OpStorageStore, Storage: storage, Operands: []ValueID{value.id}, Location: r.loc})
}

// started declares the storage saying whether a further value exists, set for
// the first one.
// Rules: rules/control-flow/flowcontrol_for.md — § 29.
func (r *scalarRange) started(first builtValue) (StorageID, error) {
	name := r.stmt.Bindings[0].Name + ".more"
	if r.plan.Direction != sema.RangeStepRuntime {
		inside, _ := r.inside(r.plan.Direction == sema.RangeStepAscending)
		exists, err := r.operate(inside, first, r.end)
		if err != nil {
			return 0, err
		}
		return r.fb.forStorage(name, r.boolType, exists, r.loc), nil
	}
	absent := false
	none := r.fb.result(Operation{Kind: OpConstBool, Bool: &absent, Location: r.loc}, r.boolType)
	more := r.fb.forStorage(name, r.boolType, none, r.loc)
	return more, r.directed(func(ascending bool) error { return r.storeInside(more, first, ascending) })
}

// storeInside records whether value is still in the range.
// Rules: rules/control-flow/flowcontrol_for.md — § 29.
func (r *scalarRange) storeInside(more StorageID, value builtValue, ascending bool) error {
	inside, _ := r.inside(ascending)
	exists, err := r.operate(inside, value, r.end)
	if err == nil {
		r.store(more, exists)
	}
	return err
}

// operate applies the operator Sema resolved for two values of the range type.
// Rules: rules/control-flow/flowcontrol_for.md — § 28.
func (r *scalarRange) operate(operator string, left, right builtValue) (builtValue, error) {
	resolved, ok := r.plan.Operators[operator]
	op := Operation{Operands: []ValueID{left.id, right.id}, Operator: operator, Location: r.loc}
	if !ok || !semanticOperatorKind(resolved, &op) {
		return builtValue{}, r.fb.unsupported("for range over "+resolved.LeftType.Name, r.stmt.Token)
	}
	switch op.Kind {
	case OpFloatCompare, OpDecimalCompare, OpIntCompare:
		if op.Kind == OpFloatCompare {
			op.FloatSemantics = resolvedFloatSemantics(r.fb.owner.module.Types, left.typ, op)
		}
		return r.fb.result(op, r.boolType), nil
	case OpFloatBinary:
		return r.fb.result(op, r.typ), nil
	}
	op.Infallible = op.Kind == OpIntBinaryChecked
	return r.fb.emitCheckedOperator(op, r.typ, nil, nil, nil)
}

// buildFloat runs value = start + (high*block + low)*step while the value is
// inside the range. An unordered bound yields no iteration.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 28–29.
func (r *scalarRange) buildFloat() error {
	fb := r.fb
	var constants [3]builtValue
	for index, lexeme := range []string{"0.0", "1.0", forRangeCounterBlock} {
		value, err := fb.buildFloatConstant(lexeme, r.typ, r.loc)
		if err != nil {
			return err
		}
		constants[index] = value
	}
	zero, one, block := constants[0], constants[1], constants[2]
	name := r.stmt.Bindings[0].Name
	low := fb.forStorage(name+".low", r.typ, zero, r.loc)
	high := fb.forStorage(name+".high", r.typ, zero, r.loc)
	chain := func(first builtValue, steps ...struct {
		operator string
		right    builtValue
	}) (builtValue, error) {
		value, err := first, error(nil)
		for _, step := range steps {
			if value, err = r.operate(step.operator, value, step.right); err != nil {
				return builtValue{}, err
			}
		}
		return value, nil
	}
	type apply = struct {
		operator string
		right    builtValue
	}
	compute := func() (builtValue, error) {
		return chain(r.load(high, r.typ), apply{"*", block}, apply{"+", r.load(low, r.typ)}, apply{"*", r.step}, apply{"+", r.start})
	}
	// A direction found at run time decides whether a value exists before the
	// loop tests it, so that the test itself stays one block.
	runtime := r.plan.Direction == sema.RangeStepRuntime
	var cursor, more StorageID
	if runtime {
		first, err := compute()
		if err != nil {
			return err
		}
		cursor = fb.forStorage(name+".cursor", r.typ, first, r.loc)
		if more, err = r.started(first); err != nil {
			return err
		}
	}
	return fb.buildProgressionLoop(r, func() (builtValue, builtValue, error) {
		if runtime {
			exists := r.load(more, r.boolType)
			return r.load(cursor, r.typ), exists, nil
		}
		value, err := compute()
		if err != nil {
			return builtValue{}, builtValue{}, err
		}
		inside, _ := r.inside(r.plan.Direction == sema.RangeStepAscending)
		exists, err := r.operate(inside, value, r.end)
		return value, exists, err
	}, func(builtValue) error {
		next, err := r.operate("+", r.load(low, r.typ), one)
		if err != nil {
			return err
		}
		full, err := r.operate(">=", next, block)
		if err != nil {
			return err
		}
		carry, keep, run := fb.newBlock(), fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{full.id}, Successors: []BranchTarget{{Block: carry.ID}, {Block: keep.ID}}, Location: r.loc})
		fb.current = keep
		r.store(low, next)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: run.ID}}, Location: r.loc})
		fb.current = carry
		carried, err := r.operate("+", r.load(high, r.typ), one)
		if err != nil {
			return err
		}
		r.store(high, carried)
		r.store(low, zero)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: run.ID}}, Location: r.loc})
		fb.current = run
		if !runtime {
			return nil
		}
		following, err := compute()
		if err != nil {
			return err
		}
		r.store(cursor, following)
		return r.directed(func(ascending bool) error { return r.storeInside(more, following, ascending) })
	})
}

// buildExact advances a cursor by exact addition. While the cursor and the
// step have opposite signs their sum cannot overflow, and once the cursor has
// the step's sign the remaining distance to end cannot; so a further value is
// decided without ever performing an overflowing increment, in a type that
// need not have a wider one.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 26, 28–29.
func (r *scalarRange) buildExact() error {
	fb := r.fb
	cursor := fb.forStorage(r.stmt.Bindings[0].Name+".cursor", r.typ, r.start, r.loc)
	more, err := r.started(r.start)
	if err != nil {
		return err
	}
	return fb.buildProgressionLoop(r, func() (builtValue, builtValue, error) {
		remaining := r.load(more, r.boolType)
		return r.load(cursor, r.typ), remaining, nil
	}, func(value builtValue) error {
		return r.directed(func(ascending bool) error { return r.advanceExact(cursor, more, value, ascending) })
	})
}

// advanceExact moves the cursor of buildExact past value in one direction.
// Rules: rules/control-flow/flowcontrol_for.md — § 29.
func (r *scalarRange) advanceExact(cursor, more StorageID, value builtValue, ascending bool) error {
	fb := r.fb
	opposite := "<"
	if !ascending {
		opposite = ">"
	}
	_, beyond := r.inside(ascending)
	before, err := r.operate(opposite, value, r.zero)
	if err != nil {
		return err
	}
	approach, measure, advance, run := fb.newBlock(), fb.newBlock(), fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{before.id}, Successors: []BranchTarget{{Block: approach.ID}, {Block: measure.ID}}, Location: r.loc})
	fb.current = approach
	next, err := r.operate("+", value, r.step)
	if err != nil {
		return err
	}
	r.store(cursor, next)
	if err := r.storeInside(more, next, ascending); err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: run.ID}}, Location: r.loc})
	fb.current = measure
	distance, err := r.operate("-", r.end, value)
	if err != nil {
		return err
	}
	reaches, err := r.operate(beyond, distance, r.step)
	if err != nil {
		return err
	}
	r.store(more, reaches)
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{reaches.id}, Successors: []BranchTarget{{Block: advance.ID}, {Block: run.ID}}, Location: r.loc})
	fb.current = advance
	if next, err = r.operate("+", value, r.step); err != nil {
		return err
	}
	r.store(cursor, next)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: run.ID}}, Location: r.loc})
	fb.current = run
	return nil
}

// buildProgressionLoop emits the loop shared by scalar progressions: head
// yields the next value and whether it exists, and advance prepares the
// following one before the body, so continue needs no step of its own.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 29–31;
// rules/compiler/semantic_ir.md — § 65.
func (fb *functionBuilder) buildProgressionLoop(r *scalarRange, head func() (value, exists builtValue, err error), advance func(builtValue) error) error {
	stmt, loc := r.stmt, r.loc
	loop := &activeLoop{id: fb.nextLoop}
	fb.nextLoop++
	record := LoopRecord{ID: loop.id, Kind: LoopForRange, ContinuesAfter: true, Location: loc}
	fb.fn.Loops = append(fb.fn.Loops, record)
	recordIndex := len(fb.fn.Loops) - 1
	loop.condition = fb.newBlock()
	record.ConditionBlock = loop.condition.ID
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeEnter, Location: loc})
	fb.current = loop.condition
	value, exists, err := head()
	if err != nil {
		return err
	}
	body := fb.newBlock()
	record.BodyBlock = body.ID
	exit := fb.loopExit(loop)
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{exists.id}, Successors: []BranchTarget{{Block: body.ID}, {Block: exit.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeCondition, Location: loc})
	fb.current = body
	yielded, err := fb.rangeValue(r.bounds, r.plan, value)
	if err != nil {
		return err
	}
	if loopBinding := stmt.Bindings[0]; !loopBinding.Discard {
		fact, ok := fb.owner.analyzer.ResolvedBindingDeclaredAt(loopBinding.Token.File, loopBinding.Token.Line, loopBinding.Token.Column)
		if !ok {
			return fb.unsupported("unresolved for binding "+loopBinding.Name, loopBinding.Token)
		}
		fb.bindings[fact.ID] = binding{value: yielded.id, typ: yielded.typ}
	}
	if err := advance(value); err != nil {
		return err
	}
	fb.loops = append(fb.loops, loop)
	err = fb.buildScope(stmt.Body)
	fb.loops = fb.loops[:len(fb.loops)-1]
	if err != nil {
		return err
	}
	if fb.current != nil {
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeBack, Location: loc})
	}
	record.ExitBlock = loop.exit.ID
	fb.current = loop.exit
	fb.fn.Loops[recordIndex] = record
	return nil
}
