package semantic

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// LoopForString is rune-by-value iteration over a string value.
const LoopForString LoopKind = "for-string"

// buildStringFor lowers `for r in text` and `for index, r in text` over a
// string value (builtin or named). The iterable is evaluated exactly once
// as an immutable string value; a hidden byte-offset cursor walks its UTF-8
// payload with string.decode-next, which yields the next Unicode scalar as
// a rune by value and the offset after it. The cursor advances before the
// body runs, so continue resumes at the next scalar. The optional first
// binding is the zero-based sequential iteration index, not a byte offset.
// Reference bindings do not exist for decoded runes and stay rejected.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 4, 5, 19
//   - rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10-11
func (fb *functionBuilder) buildStringFor(stmt *ast.ForStatement, source sema.Type) (bool, error) {
	if source.Kind == sema.ReferenceType && source.Element != nil {
		source = *source.Element
	}
	if !sema.IsStringValueType(source) || fb.owner.maxPackage < stringValuePackage {
		return false, nil
	}
	if stmt.Step != nil || len(stmt.Bindings) == 0 || len(stmt.Bindings) > 2 {
		return true, fb.unsupported("string for binding form", stmt.Token)
	}
	for _, binding := range stmt.Bindings {
		if binding.Mode != ast.ForBindingValue {
			return true, fb.unsupported("string for with a reference binding", binding.Token)
		}
	}
	loc := location(stmt.Token)
	text, err := fb.buildStringOperand(stmt.Iterable, stmt.Token)
	if err != nil {
		return true, err
	}
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	boolType, err := fb.boolType()
	if err != nil {
		return true, err
	}
	runeType, err := fb.owner.internType(sema.Type{Kind: sema.RuneType, Name: "rune"})
	if err != nil {
		return true, err
	}
	zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, uintType)
	valueBinding := stmt.Bindings[len(stmt.Bindings)-1]
	cursor := fb.forStorage(valueBinding.Name+".cursor", uintType, zero, loc)
	// The index has the binding's resolved integer type (flowcontrol_for.md § 19).
	var index StorageID
	indexType := uintType
	if len(stmt.Bindings) == 2 {
		first := stmt.Bindings[0]
		if fact, ok := fb.owner.analyzer.ResolvedBindingDeclaredAt(first.Token.File, first.Token.Line, first.Token.Column); ok && !first.Discard {
			if indexType, err = fb.owner.internType(fact.Type); err != nil {
				return true, err
			}
		}
		start := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, indexType)
		index = fb.forStorage(first.Name+".index", indexType, start, loc)
	}

	loop := &activeLoop{id: fb.nextLoop}
	fb.nextLoop++
	record := LoopRecord{ID: loop.id, Kind: LoopForString, ContinuesAfter: true, Location: loc}
	fb.fn.Loops = append(fb.fn.Loops, record)
	recordIndex := len(fb.fn.Loops) - 1
	loop.condition = fb.newBlock()
	record.ConditionBlock = loop.condition.ID
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeEnter, Location: loc})
	fb.current = loop.condition
	position := fb.result(Operation{Kind: OpStorageLoad, Storage: cursor, Location: loc}, uintType)
	has, decoded, next := fb.newValue(boolType, OwnershipImmediate, loc), fb.newValue(runeType, OwnershipImmediate, loc), fb.newValue(uintType, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: OpStringDecodeNext, Operands: []ValueID{text.id, position.id}, Results: []Value{has, decoded, next}, Location: loc})
	body := fb.newBlock()
	record.BodyBlock = body.ID
	exit := fb.loopExit(loop)
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{has.ID}, Successors: []BranchTarget{{Block: body.ID}, {Block: exit.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeCondition, Location: loc})

	fb.current = body
	fb.emit(Operation{Kind: OpStorageStore, Storage: cursor, Operands: []ValueID{next.ID}, Location: loc})
	bind := func(source ast.ForBinding, value builtValue) error {
		if source.Discard {
			return nil
		}
		fact, ok := fb.owner.analyzer.ResolvedBindingDeclaredAt(source.Token.File, source.Token.Line, source.Token.Column)
		if !ok {
			return fb.unsupported("unresolved for binding "+source.Name, source.Token)
		}
		fb.bindings[fact.ID] = binding{value: value.id, typ: value.typ}
		return nil
	}
	if len(stmt.Bindings) == 2 {
		current := fb.result(Operation{Kind: OpStorageLoad, Storage: index, Location: loc}, indexType)
		if err := bind(stmt.Bindings[0], current); err != nil {
			return true, err
		}
		step := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(1), Location: loc}, indexType)
		advanced, err := fb.forAdd(current, step, indexType, loc)
		if err != nil {
			return true, err
		}
		fb.emit(Operation{Kind: OpStorageStore, Storage: index, Operands: []ValueID{advanced.id}, Location: loc})
	}
	if err := bind(valueBinding, builtValue{id: decoded.ID, typ: runeType}); err != nil {
		return true, err
	}
	fb.loops = append(fb.loops, loop)
	err = fb.buildScope(stmt.Body)
	fb.loops = fb.loops[:len(fb.loops)-1]
	if err != nil {
		return true, err
	}
	if fb.current != nil {
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeBack, Location: loc})
	}
	record.ExitBlock = loop.exit.ID
	fb.current = loop.exit
	fb.fn.Loops[recordIndex] = record
	return true, nil
}
