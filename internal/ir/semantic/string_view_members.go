package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// OpStringViewText observes the UTF-8 text of a view as a string value that
// shares the view's bytes. Only string observations and a materialization of
// the same evaluation read it, so it never outlives the view's borrow.
// Rules: rules/library/core-library.md — §5.8; rules/compiler/semantic_ir.md — §17(9).
const OpStringViewText OpKind = "string-view.text"

// buildStringViewText validates the view and observes its text.
// Rules: rules/library/core-library.md — §5.8; rules/memory/borrowing.md — §5.5.
func (fb *functionBuilder) buildStringViewText(expr ast.Expression, loc Location) (builtValue, error) {
	view, facts, err := fb.stringViewSourceValue(expr)
	if err != nil {
		return builtValue{}, err
	}
	return fb.stringViewText(view, facts, loc)
}

// stringViewText observes the text of an evaluated view.
// Rules: rules/library/core-library.md — §5.8.
func (fb *functionBuilder) stringViewText(view builtValue, facts *ReferenceMetadata, loc Location) (builtValue, error) {
	guard, err := fb.validateReference(view, facts, loc)
	if err != nil {
		return builtValue{}, err
	}
	stringType := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
	return fb.result(Operation{Kind: OpStringViewText, Operands: []ValueID{view.id}, ReferenceGuard: guard, Location: loc}, stringType), nil
}

// verifyStringViewText checks the operand and result types and that the text
// feeds only string observations and materializations.
// Rules: rules/library/core-library.md — §5.8; rules/compiler/semantic_ir.md — §17(9).
func verifyStringViewText(types *TypeTable, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) != 1 || len(op.Results) != 1 || len(op.Successors) != 0 || op.Reference != nil {
		return fmt.Errorf("string-view.text requires one view and one string result")
	}
	if !isStringViewType(types, values[op.Operands[0]].Type) || !typeHasKind(types, op.Results[0].Type, TypeString) {
		return fmt.Errorf("string-view.text requires a StringView and a string result")
	}
	return nil
}

// verifyStringViewTextUses rejects a text observation that leaves the string
// operations of its own evaluation: it could outlive the view's borrow.
// Rules: rules/memory/borrowing.md — §5.5; rules/library/core-library.md — §5.8.
func verifyStringViewTextUses(fn *Function) error {
	texts := map[ValueID]bool{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpStringViewText && len(op.Results) == 1 {
				texts[op.Results[0].ID] = true
			}
		}
	}
	if len(texts) == 0 {
		return nil
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			for _, operand := range operationOperands(op) {
				if !texts[operand] {
					continue
				}
				switch op.Kind {
				case OpStringByteAt, OpStringDecodeNext, OpStringStartsWith, OpStringMaterialize:
				default:
					return fmt.Errorf("the text %%%d of a view escapes through %s", operand, op.Kind)
				}
			}
		}
	}
	return nil
}

// buildStringViewMethod lowers the read-only members. IsEmpty is `Len == 0`;
// the readers, StartsWith and ToString observe the view's text and use the
// string operations, so a view and a string share one decoder, one byte
// reader and one materialization.
// Rules: rules/library/core-library.md — §5.8.
func (fb *functionBuilder) buildStringViewMethod(call *ast.CallExpression, member *ast.MemberExpression, known sema.CompilerKnownMember) (builtValue, error) {
	loc := location(call.Token)
	if known.ID == "CKM-STRINGVIEW-ISEMPTY" {
		length, err := fb.buildStringViewLength(&ast.MemberExpression{Token: member.Token, Object: member.Object, Property: member.Property}, false)
		if err != nil {
			return builtValue{}, err
		}
		boolType, err := fb.boolType()
		if err != nil {
			return builtValue{}, err
		}
		zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, length.typ)
		return fb.forCompare(IntegerCompareEQ, length, zero, boolType, loc), nil
	}
	resultSema, typed := fb.owner.analyzer.TypeOf(call)
	if !typed {
		return builtValue{}, fb.unsupported("StringView."+known.Name+" without a resolved result", call.Token)
	}
	resultType, err := fb.owner.internType(resultSema)
	if err != nil {
		return builtValue{}, err
	}
	switch known.ID {
	case "CKM-STRINGVIEW-TOSTRING":
		return fb.buildStringViewToString(member, resultType, loc)
	case "CKM-STRINGVIEW-STARTSWITH":
		text, err := fb.buildStringViewText(member.Object, loc)
		if err != nil {
			return builtValue{}, err
		}
		prefix, err := fb.buildExpr(call.Arguments[0], fb.owner.module.Types.stringViewType())
		if err != nil {
			return builtValue{}, err
		}
		facts := fb.references[prefix.id]
		if facts == nil {
			return builtValue{}, fb.unsupported("StringView.StartsWith prefix without reference facts", call.Token)
		}
		prefixText, err := fb.stringViewText(prefix, facts, loc)
		if err != nil {
			return builtValue{}, err
		}
		return fb.result(Operation{Kind: OpStringStartsWith, Operands: []ValueID{text.id, prefixText.id}, Location: loc}, resultType), nil
	}
	return fb.buildStringViewReader(call, member, known.ID, resultType, loc)
}

// buildStringViewToString copies the view's text into an independent string of
// the active allocation context.
// Rules: rules/library/core-library.md — §5.8; rules/memory/allocation.md — §17.
func (fb *functionBuilder) buildStringViewToString(member *ast.MemberExpression, resultType TypeID, loc Location) (builtValue, error) {
	carrier, ok := fb.owner.module.Types.Lookup(resultType)
	if !ok || carrier.Kind != TypeResult {
		return builtValue{}, fmt.Errorf("StringView.ToString must return Result[string, StringError]")
	}
	if fb.allocationContext == nil || !fb.owner.lowersAllocationContexts() {
		return builtValue{}, fb.unsupported("StringView.ToString without a resolved allocation capability", member.Property.Token)
	}
	text, err := fb.buildStringViewText(member.Object, loc)
	if err != nil {
		return builtValue{}, err
	}
	context := *fb.allocationContext
	facts := &StringMaterializationFacts{
		Segments:  []sema.StringConcatSegmentKind{sema.StringConcatString},
		Failure:   sema.StringMaterializationTry,
		ErrorType: carrier.Error,
	}
	return fb.result(Operation{Kind: OpStringMaterialize, Operands: []ValueID{context.Value, text.id}, StringMaterialization: facts, AllocationContext: &context, Location: loc}, resultType), nil
}

// buildStringViewReader lowers GetRune/RuneAt, which walk the scalars to a
// rune index, and GetByte/ByteAt/CharAt, which read one encoded byte. The Get
// forms join Ok(value) and Err(IndexError.OutOfBounds); the At forms end at the
// ordinary bounds panic.
// Rules: rules/library/core-library.md — §5.8.
func (fb *functionBuilder) buildStringViewReader(call *ast.CallExpression, member *ast.MemberExpression, id string, resultType TypeID, loc Location) (builtValue, error) {
	runes := id == "CKM-STRINGVIEW-GETRUNE" || id == "CKM-STRINGVIEW-RUNEAT"
	fallible := id == "CKM-STRINGVIEW-GETRUNE" || id == "CKM-STRINGVIEW-GETBYTE"
	if !runes && !fallible && id != "CKM-STRINGVIEW-BYTEAT" && id != "CKM-STRINGVIEW-CHARAT" {
		return builtValue{}, fb.unsupported("StringView member "+id, call.Token)
	}
	elementType := resultType
	var errorType TypeID
	var outOfBounds EnumCaseID
	if fallible {
		carrier, ok := fb.owner.module.Types.Lookup(resultType)
		if !ok || carrier.Kind != TypeResult {
			return builtValue{}, fmt.Errorf("%s must return a Result", id)
		}
		elementType, errorType = carrier.Success, carrier.Error
		definition, ok := fb.owner.enumDefinition(errorType)
		if !ok {
			return builtValue{}, fb.unsupported("IndexError enum definition", call.Token)
		}
		if outOfBounds, ok = enumCaseIDByName(definition, "OutOfBounds"); !ok {
			return builtValue{}, fb.unsupported("IndexError.OutOfBounds", call.Token)
		}
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	text, err := fb.buildStringViewText(member.Object, loc)
	if err != nil {
		return builtValue{}, err
	}
	index, err := fb.buildExpr(call.Arguments[0], uintType)
	if err != nil {
		return builtValue{}, err
	}
	found, failure := fb.newBlock(), fb.newBlock()
	var element Value
	read := func(kind OpKind, position builtValue) (Value, Value) {
		has, next := fb.newValue(boolType, OwnershipImmediate, loc), fb.newValue(uintType, OwnershipImmediate, loc)
		element = fb.newValue(elementType, OwnershipImmediate, loc)
		fb.emit(Operation{Kind: kind, Operands: []ValueID{text.id, position.id}, Results: []Value{has, element, next}, Location: loc})
		return has, next
	}
	if !runes {
		has, _ := read(OpStringByteAt, index)
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{has.ID}, Successors: []BranchTarget{{Block: found.ID}, {Block: failure.ID}}, Location: loc})
	} else if err := fb.walkStringViewRunes(index, uintType, boolType, found, failure, loc, func(position builtValue) (Value, Value, Value) {
		has, next := read(OpStringDecodeNext, position)
		return has, element, next
	}); err != nil {
		return builtValue{}, err
	}
	if !fallible {
		fb.current = failure
		fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "string-view-index", Location: loc})
		fb.current = found
		return builtValue{id: element.ID, typ: elementType}, nil
	}
	join := fb.newBlock()
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	join.Parameters = []Value{joined}
	finish := func(block *Block, outcome func() builtValue) {
		fb.current = block
		value := outcome()
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{value.id}}}, Location: loc})
	}
	finish(found, func() builtValue {
		return fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{element.ID}, Location: loc}, resultType)
	})
	finish(failure, func() builtValue {
		reason := fb.result(Operation{Kind: OpEnumConstant, EnumCase: outOfBounds, Location: loc}, errorType)
		return fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{reason.id}, Location: loc}, resultType)
	})
	fb.current = join
	return builtValue{id: joined.ID, typ: resultType}, nil
}

// walkStringViewRunes decodes scalars until `remaining` reaches zero: found is
// reached with the scalar at the rune index, failure when the text ends first.
// Rules: rules/library/core-library.md — §5.8; rules/control-flow/flowcontrol_for.md — §19.
func (fb *functionBuilder) walkStringViewRunes(index builtValue, uintType, boolType TypeID, found, failure *Block, loc Location, decode func(position builtValue) (Value, Value, Value)) error {
	zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, uintType)
	cursor := fb.forStorage("view.cursor", uintType, zero, loc)
	passed := fb.forStorage("view.rune", uintType, zero, loc)
	loop := &activeLoop{id: fb.nextLoop}
	fb.nextLoop++
	record := LoopRecord{ID: loop.id, Kind: LoopForRange, ContinuesAfter: true, Location: loc}
	recordIndex := len(fb.fn.Loops)
	fb.fn.Loops = append(fb.fn.Loops, record)
	condition, body, following := fb.newBlock(), fb.newBlock(), fb.newBlock()
	record.ConditionBlock, record.BodyBlock, record.ExitBlock = condition.ID, body.ID, failure.ID
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeEnter, Location: loc})

	fb.current = condition
	has, _, next := decode(fb.result(Operation{Kind: OpStorageLoad, Storage: cursor, Location: loc}, uintType))
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{has.ID}, Successors: []BranchTarget{{Block: body.ID}, {Block: failure.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeCondition, Location: loc})

	fb.current = body
	current := fb.result(Operation{Kind: OpStorageLoad, Storage: passed, Location: loc}, uintType)
	reached := fb.forCompare(IntegerCompareEQ, current, index, boolType, loc)
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{reached.id}, Successors: []BranchTarget{{Block: found.ID}, {Block: following.ID}}, Location: loc})

	fb.current = following
	one := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(1), Location: loc}, uintType)
	advanced, err := fb.forAdd(current, one, uintType, loc)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpStorageStore, Storage: passed, Operands: []ValueID{advanced.id}, Location: loc})
	fb.emit(Operation{Kind: OpStorageStore, Storage: cursor, Operands: []ValueID{next.ID}, Location: loc})
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeBack, Location: loc})
	fb.fn.Loops[recordIndex] = record
	return nil
}
