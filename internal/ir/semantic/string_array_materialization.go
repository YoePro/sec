package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildStringArrayMaterialization lowers ToByteArray, ToCharArray and
// ToRuneArray of a string value from Sema's value-read plan. The receiver is
// evaluated once as a string value (no Place and no view: an immutable
// string value cannot change during the call). A compiler-internal
// temporary owner starts as the empty array; a hidden byte-offset cursor
// walks the payload with string.byte-at (one element per encoded UTF-8
// byte, char keeping the byte's numeric value) or string.decode-next (one
// rune per Unicode scalar), and each element is appended through the
// ordinary P18 growth protocol, so the owner always holds an initialized
// prefix. When the payload ends the owner moves into Ok; a failed growth
// destroys the initialized prefix and ends/reclaims the backing through the
// owner's destruction plan (partial construction) before
// Err(CollectionError.AllocationFailed). No panic endpoint exists and
// nothing aliases the string.
// Rules: rules/library/core-library.md — § 5.3 (ToByteArray, ToCharArray,
// ToRuneArray); rules/compiler/compiler_known_members.md — `ToByteArray()`,
// `ToCharArray()`, `ToRuneArray()`;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 25-37, 54, 72-73;
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10-11.
func (fb *functionBuilder) buildStringArrayMaterialization(call *ast.CallExpression, member *ast.MemberExpression, plan sema.ResolvedStringArrayMaterializationPlan) (builtValue, error) {
	token := member.Property.Token
	loc := location(token)
	allocation := plan.Allocation
	name := member.Property.Value
	if fb.owner.maxPackage < dynamicArrayLoweringPackage {
		return builtValue{}, fb.unsupported("string."+name+" materialization (P18)", token)
	}
	if allocation.Allocation == 0 || allocation.Transition.Domain == 0 ||
		allocation.Transition.WhenAbsent != sema.BackingTransitionEstablishDomain || allocation.Transition.Growth != sema.BackingTransitionAdvanceEpoch {
		return builtValue{}, fb.unsupported("string."+name+" without complete allocation and transition facts", token)
	}
	read := OpStringByteAt
	if plan.Element == "rune" {
		read = OpStringDecodeNext
	}
	resultType, err := fb.owner.internType(plan.ResultType)
	if err != nil {
		return builtValue{}, err
	}
	arrayType, err := fb.owner.internType(allocation.ArrayType)
	if err != nil {
		return builtValue{}, err
	}
	elementType, err := fb.owner.internType(allocation.ElementType)
	if err != nil {
		return builtValue{}, err
	}
	collectionType, err := fb.owner.internType(allocation.FailureType)
	if err != nil {
		return builtValue{}, err
	}
	allocationType, err := fb.owner.internType(allocation.AllocationFailureType)
	if err != nil {
		return builtValue{}, err
	}
	collection, ok := fb.owner.enumDefinition(collectionType)
	if !ok {
		return builtValue{}, fb.unsupported("CollectionError enum definition", token)
	}
	allocationFailed, ok := enumCaseIDByName(collection, "AllocationFailed")
	if !ok {
		return builtValue{}, fb.unsupported("CollectionError.AllocationFailed", token)
	}
	destroyPlan, err := fb.owner.importDestructionPlans(sema.ResolveDestructionPlans(allocation.ArrayType), allocation.ArrayType)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})

	source, err := fb.buildStringOperand(member.Object, token)
	if err != nil {
		return builtValue{}, err
	}

	// The temporary owner: the empty array in compiler storage.
	id := fb.nextStorage
	fb.nextStorage++
	fb.fn.Storages = append(fb.fn.Storages, Storage{ID: id, Name: name + ".result", Type: arrayType, Mutable: true, Class: StorageLocalAutomatic, AddressTaken: true, Location: loc})
	fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: loc})
	stored := ownedStorage{storage: id, place: plan.Owner.Place, typ: arrayType, scope: fb.currentCleanupScope()}
	empty := fb.newValue(arrayType, OwnershipOwned, loc)
	fb.emit(Operation{Kind: OpDynamicArrayEmpty, Results: []Value{empty}, Location: loc})
	fb.emit(Operation{Kind: OpOwnInitializePlace, Operands: []ValueID{fb.ownedStoragePlace(stored, token).id, empty.ID}, Ownership: &OwnershipFacts{}, Location: loc})

	zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, uintType)
	cursor := fb.forStorage(name+".cursor", uintType, zero, loc)
	loop := &activeLoop{id: fb.nextLoop}
	fb.nextLoop++
	record := LoopRecord{ID: loop.id, Kind: LoopForRange, ContinuesAfter: true, Location: loc}
	recordIndex := len(fb.fn.Loops)
	fb.fn.Loops = append(fb.fn.Loops, record)
	condition, body, done, failure, join := fb.newBlock(), fb.newBlock(), fb.newBlock(), fb.newBlock(), fb.newBlock()
	record.ConditionBlock, record.BodyBlock, record.ExitBlock = condition.ID, body.ID, done.ID
	allocationError := fb.newValue(allocationType, OwnershipImmediate, loc)
	failure.Parameters = []Value{allocationError}
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	join.Parameters = []Value{joined}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeEnter, Location: loc})

	fb.current = condition
	position := fb.result(Operation{Kind: OpStorageLoad, Storage: cursor, Location: loc}, uintType)
	has, element, next := fb.newValue(boolType, OwnershipImmediate, loc), fb.newValue(elementType, OwnershipImmediate, loc), fb.newValue(uintType, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: read, Operands: []ValueID{source.id, position.id}, Results: []Value{has, element, next}, Location: loc})
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{has.ID}, Successors: []BranchTarget{{Block: body.ID}, {Block: done.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeCondition, Location: loc})

	fb.current = body
	fb.emit(Operation{Kind: OpStorageStore, Storage: cursor, Operands: []ValueID{next.ID}, Location: loc})
	owner := fb.ownedStoragePlace(stored, token)
	if err := fb.emitEnsuredAppend(owner, Operation{Kind: OpDynamicArrayAppendPrepared, Operands: []ValueID{owner.id, element.ID}, Location: loc}, big.NewInt(1), allocation, allocationType, failure, loc); err != nil {
		return builtValue{}, err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeBack, Location: loc})

	fb.current = done
	finished := fb.ownedStoragePlace(stored, token)
	moved := fb.result(Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{finished.id}, Ownership: &OwnershipFacts{}, Location: loc}, arrayType)
	success := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{moved.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{success.id}}}, Location: loc})

	fb.current = failure
	partial := fb.ownedStoragePlace(stored, token)
	fb.emit(Operation{Kind: OpOwnDestroyPlace, Operands: []ValueID{partial.id}, Ownership: &OwnershipFacts{Cause: "temporary-end", DestructionPlan: destroyPlan}, Location: loc})
	reason := fb.result(Operation{Kind: OpEnumConstant, EnumCase: allocationFailed, Location: loc}, collectionType)
	failed := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{reason.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{failed.id}}}, Location: loc})

	fb.fn.Loops[recordIndex] = record
	fb.current = join
	if resolved, ok := fb.owner.module.Types.Lookup(resultType); !ok || resolved.Kind != TypeResult {
		return builtValue{}, fmt.Errorf("%s result type is not a Result", name)
	}
	return builtValue{id: joined.ID, typ: resultType}, nil
}
