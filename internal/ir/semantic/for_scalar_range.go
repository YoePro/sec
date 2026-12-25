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

// buildScalarRangeFor lowers a float or decimal range with an explicit step.
// Bounds and step are evaluated once, in order. A float value is
// start + n*step for the iteration number n, so no rounding error accumulates
// from one iteration to the next. A decimal value advances by exact checked
// decimal addition, and only when a further value exists.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 23, 26, 28, 29
//   - rules/foundations/operators.md — §§ 24, 27 (float and decimal arithmetic)
//   - rules/compiler/semantic_ir.md — § 65
func (fb *functionBuilder) buildScalarRangeFor(stmt *ast.ForStatement, rangeExpr *ast.RangeExpression, elementType sema.Type) error {
	plan, ok := fb.owner.analyzer.ResolvedForRangeProgressionOf(stmt)
	if !ok {
		return fb.unsupported("for range with a step that is not a compile-time constant", stmt.StepToken)
	}
	typeID, err := fb.owner.internType(elementType)
	if err != nil {
		return err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return err
	}
	var operands [3]builtValue
	for index, expression := range []ast.Expression{rangeExpr.Start, rangeExpr.End, stmt.Step} {
		if operands[index], err = fb.buildExpr(expression, typeID); err != nil {
			return err
		}
		if operands[index].typ != typeID {
			return fb.unsupported("for range bounds of different representation", rangeExpr.Token)
		}
	}
	progression := &scalarRange{fb: fb, stmt: stmt, plan: plan, typ: typeID, boolType: boolType, loc: location(stmt.Token),
		start: operands[0], end: operands[1], step: operands[2], inside: "<=", beyond: ">="}
	if !plan.Ascending {
		progression.inside, progression.beyond = ">=", "<="
	}
	if rangeExpr.Exclusive {
		progression.inside, progression.beyond = progression.inside[:1], progression.beyond[:1]
	}
	if elementType.Kind == sema.FloatType {
		return progression.buildFloat()
	}
	return progression.buildDecimal()
}

// scalarRange holds the once-evaluated parts of a float or decimal range.
type scalarRange struct {
	fb               *functionBuilder
	stmt             *ast.ForStatement
	plan             sema.ResolvedForRangeProgression
	typ, boolType    TypeID
	loc              Location
	start, end, step builtValue
	// inside tests a value against end; beyond tests the remaining distance
	// against the step.
	inside, beyond string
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
	case OpFloatCompare, OpDecimalCompare:
		if op.Kind == OpFloatCompare {
			op.FloatSemantics = resolvedFloatSemantics(r.fb.owner.module.Types, left.typ, op)
		}
		return r.fb.result(op, r.boolType), nil
	case OpFloatBinary:
		return r.fb.result(op, r.typ), nil
	}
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
	load := func(storage StorageID) builtValue {
		return fb.result(Operation{Kind: OpStorageLoad, Storage: storage, Location: r.loc}, r.typ)
	}
	store := func(storage StorageID, value builtValue) {
		fb.emit(Operation{Kind: OpStorageStore, Storage: storage, Operands: []ValueID{value.id}, Location: r.loc})
	}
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
	return fb.buildProgressionLoop(r.stmt, r.typ, r.loc, func() (builtValue, builtValue, error) {
		value, err := chain(load(high), apply{"*", block}, apply{"+", load(low)}, apply{"*", r.step}, apply{"+", r.start})
		if err != nil {
			return builtValue{}, builtValue{}, err
		}
		inside, err := r.operate(r.inside, value, r.end)
		return value, inside, err
	}, func(builtValue) error {
		next, err := r.operate("+", load(low), one)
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
		store(low, next)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: run.ID}}, Location: r.loc})
		fb.current = carry
		carried, err := r.operate("+", load(high), one)
		if err != nil {
			return err
		}
		store(high, carried)
		store(low, zero)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: run.ID}}, Location: r.loc})
		fb.current = run
		return nil
	})
}

// buildDecimal advances a cursor by exact addition. While the cursor and the
// step have opposite signs their sum cannot overflow, and once the cursor has
// the step's sign the remaining distance to end cannot; so a further value is
// decided without ever performing an overflowing increment.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 28–29.
func (r *scalarRange) buildDecimal() error {
	fb := r.fb
	inside, err := r.operate(r.inside, r.start, r.end)
	if err != nil {
		return err
	}
	zero, err := fb.buildResolvedDefault(r.plan.Type, sema.DefaultValueOf(r.plan.Type), r.loc)
	if err != nil {
		return err
	}
	name := r.stmt.Bindings[0].Name
	cursor := fb.forStorage(name+".cursor", r.typ, r.start, r.loc)
	more := fb.forStorage(name+".more", r.boolType, inside, r.loc)
	store := func(storage StorageID, value builtValue) {
		fb.emit(Operation{Kind: OpStorageStore, Storage: storage, Operands: []ValueID{value.id}, Location: r.loc})
	}
	opposite := "<"
	if !r.plan.Ascending {
		opposite = ">"
	}
	return fb.buildProgressionLoop(r.stmt, r.typ, r.loc, func() (builtValue, builtValue, error) {
		remaining := fb.result(Operation{Kind: OpStorageLoad, Storage: more, Location: r.loc}, r.boolType)
		return fb.result(Operation{Kind: OpStorageLoad, Storage: cursor, Location: r.loc}, r.typ), remaining, nil
	}, func(value builtValue) error {
		before, err := r.operate(opposite, value, zero)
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
		still, err := r.operate(r.inside, next, r.end)
		if err != nil {
			return err
		}
		store(cursor, next)
		store(more, still)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: run.ID}}, Location: r.loc})
		fb.current = measure
		distance, err := r.operate("-", r.end, value)
		if err != nil {
			return err
		}
		reaches, err := r.operate(r.beyond, distance, r.step)
		if err != nil {
			return err
		}
		store(more, reaches)
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{reaches.id}, Successors: []BranchTarget{{Block: advance.ID}, {Block: run.ID}}, Location: r.loc})
		fb.current = advance
		if next, err = r.operate("+", value, r.step); err != nil {
			return err
		}
		store(cursor, next)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: run.ID}}, Location: r.loc})
		fb.current = run
		return nil
	})
}

// buildProgressionLoop emits the loop shared by scalar progressions: head
// yields the next value and whether it exists, and advance prepares the
// following one before the body, so continue needs no step of its own.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 29–31;
// rules/compiler/semantic_ir.md — § 65.
func (fb *functionBuilder) buildProgressionLoop(stmt *ast.ForStatement, typeID TypeID, loc Location, head func() (value, exists builtValue, err error), advance func(builtValue) error) error {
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
	if loopBinding := stmt.Bindings[0]; !loopBinding.Discard {
		fact, ok := fb.owner.analyzer.ResolvedBindingDeclaredAt(loopBinding.Token.File, loopBinding.Token.Line, loopBinding.Token.Column)
		if !ok {
			return fb.unsupported("unresolved for binding "+loopBinding.Name, loopBinding.Token)
		}
		fb.bindings[fact.ID] = binding{value: value.id, typ: typeID}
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
