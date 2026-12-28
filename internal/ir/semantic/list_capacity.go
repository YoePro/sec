package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildListCapacity lowers `items.Capacity` of a dynamic list: a uint
// observation of the owner Place that neither moves nor reads an element.
// Rules: rules/collections/collections.md — § 13.4.
func (fb *functionBuilder) buildListCapacity(member *ast.MemberExpression) (builtValue, error) {
	owner, err := fb.dynamicArrayOwnerPlace(member.Object)
	if err != nil {
		return builtValue{}, err
	}
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	return fb.result(Operation{Kind: OpDynamicArrayCapacity, Operands: []ValueID{owner.id}, Location: location(member.Property.Token)}, uintType), nil
}

// buildListReservation lowers `items.Reserve(n)` and `list[T].WithCapacity(n)`.
// A request for zero elements succeeds without touching the owner; any other
// one runs the growth protocol of Append for n further elements and adds
// none. WithCapacity reserves in a fresh empty owner that becomes the result
// only on success. A failure leaves the owner unchanged and reports
// SizeOverflow for an unrepresentable size and AllocationFailed otherwise.
// Rules: rules/collections/collections.md — §§ 13.12, 16;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 25–31, 58–67.
func (fb *functionBuilder) buildListReservation(call *ast.CallExpression, member *ast.MemberExpression, plan sema.ResolvedAllocationOperationPlan) (builtValue, error) {
	token, creates := member.Property.Token, plan.Operation == sema.AllocationListWithCapacity
	loc := location(token)
	if len(call.Arguments) != 1 || plan.Receiver == nil || plan.MayAllocate && (plan.Allocation == 0 || plan.Transition.Domain == 0) {
		return builtValue{}, fb.unsupported("list reservation without complete resolved allocation facts", token)
	}
	resultSema, ok := fb.owner.analyzer.TypeOf(call)
	if !ok {
		return builtValue{}, fmt.Errorf("%s has no resolved result type", member.Property.Value)
	}
	resultType, err := fb.owner.internType(resultSema)
	if err != nil {
		return builtValue{}, err
	}
	listType, err := fb.owner.internType(plan.ArrayType)
	if err != nil {
		return builtValue{}, err
	}
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})

	// The receiver Place first, then the request.
	var stored ownedStorage
	var owner builtValue
	if !creates {
		if owner, err = fb.dynamicArrayOwnerPlace(member.Object); err != nil {
			return builtValue{}, err
		}
		if typ, _ := fb.owner.module.Types.Lookup(owner.typ); !typ.Mutable {
			return builtValue{}, fmt.Errorf("Reserve on a read-only owner Place")
		}
	}
	requested, err := fb.buildExpr(call.Arguments[0], uintType)
	if err != nil {
		return builtValue{}, err
	}
	if !plan.MayAllocate {
		// No backing is requested, so no allocation context is needed.
		success := Operation{Kind: OpResultOk, Location: loc}
		if creates {
			success.Operands = []ValueID{fb.buildDynamicArrayEmpty(listType, loc).id}
		}
		return fb.result(success, resultType), nil
	}
	if creates {
		id := fb.nextStorage
		fb.nextStorage++
		fb.fn.Storages = append(fb.fn.Storages, Storage{ID: id, Name: "WithCapacity.result", Type: listType, Mutable: true, Class: StorageLocalAutomatic, AddressTaken: true, Location: loc})
		fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: loc})
		stored = ownedStorage{storage: id, place: plan.Receiver.Place, typ: listType, scope: fb.currentCleanupScope()}
		empty := fb.buildDynamicArrayEmpty(listType, loc)
		owner = fb.ownedStoragePlace(stored, token)
		fb.emit(Operation{Kind: OpOwnInitializePlace, Operands: []ValueID{owner.id, empty.id}, Ownership: &OwnershipFacts{}, Location: loc})
	}
	allocationType, err := fb.owner.internType(plan.AllocationFailureType)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}

	growth, done, failure, join := fb.newBlock(), fb.newBlock(), fb.newBlock(), fb.newBlock()
	reason := fb.newValue(allocationType, OwnershipImmediate, loc)
	failure.Parameters = []Value{reason}
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	join.Parameters = []Value{joined}
	zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, uintType)
	nothing := fb.forCompare(IntegerCompareEQ, requested, zero, boolType, loc)
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{nothing.id}, Successors: []BranchTarget{{Block: done.ID}, {Block: growth.ID}}, Location: loc})

	fb.current = growth
	if err := fb.emitEnsuredCapacity(owner, nil, &requested, plan, allocationType, failure, loc); err != nil {
		return builtValue{}, err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: done.ID}}, Location: loc})

	finish := func(operation Operation) {
		operation.Location = loc
		value := fb.result(operation, resultType)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{value.id}}}, Location: loc})
	}
	fb.current = done
	success := Operation{Kind: OpResultOk}
	if creates {
		created := fb.ownedStoragePlace(stored, token)
		success.Operands = []ValueID{fb.result(Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{created.id}, Ownership: &OwnershipFacts{}, Location: loc}, listType).id}
	}
	finish(success)

	fb.current = failure
	if creates {
		destroyPlan, err := fb.owner.importDestructionPlans(sema.ResolveDestructionPlans(plan.ArrayType), plan.ArrayType)
		if err != nil {
			return builtValue{}, err
		}
		unused := fb.ownedStoragePlace(stored, token)
		fb.emit(Operation{Kind: OpOwnDestroyPlace, Operands: []ValueID{unused.id}, Ownership: &OwnershipFacts{Cause: "temporary-end", DestructionPlan: destroyPlan}, Location: loc})
	}
	mapped, err := fb.reservationFailure(builtValue{id: reason.ID, typ: allocationType}, plan.FailureType, loc)
	if err != nil {
		return builtValue{}, err
	}
	finish(Operation{Kind: OpResultErr, Operands: []ValueID{mapped.id}})

	fb.current = join
	return builtValue{id: joined.ID, typ: resultType}, nil
}

// reservationFailure maps the allocation layer's reason to the public
// CollectionError of a reservation.
// Rules: rules/collections/collections.md — § 16, the MD-058 table.
func (fb *functionBuilder) reservationFailure(reason builtValue, failure sema.Type, loc Location) (builtValue, error) {
	collectionType, err := fb.owner.internType(failure)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	allocation, known := fb.owner.enumDefinition(reason.typ)
	collection, declared := fb.owner.enumDefinition(collectionType)
	invalid, hasInvalid := enumCaseIDByName(allocation, "InvalidSize")
	overflow, hasOverflow := enumCaseIDByName(collection, "SizeOverflow")
	refused, hasRefused := enumCaseIDByName(collection, "AllocationFailed")
	if !known || !declared || !hasInvalid || !hasOverflow || !hasRefused {
		return builtValue{}, fmt.Errorf("AllocationError or CollectionError lacks its canonical cases")
	}
	size := fb.result(Operation{Kind: OpEnumConstant, EnumCase: invalid, Location: loc}, reason.typ)
	oversized := fb.result(Operation{Kind: OpEnumCompare, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{reason.id, size.id}, Location: loc}, boolType)
	large, memory, chosen := fb.newBlock(), fb.newBlock(), fb.newBlock()
	mapped := fb.newValue(collectionType, OwnershipImmediate, loc)
	chosen.Parameters = []Value{mapped}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{oversized.id}, Successors: []BranchTarget{{Block: large.ID}, {Block: memory.ID}}, Location: loc})
	for _, arm := range []struct {
		block *Block
		entry EnumCaseID
	}{{large, overflow}, {memory, refused}} {
		fb.current = arm.block
		value := fb.result(Operation{Kind: OpEnumConstant, EnumCase: arm.entry, Location: loc}, collectionType)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: chosen.ID, Arguments: []ValueID{value.id}}}, Location: loc})
	}
	fb.current = chosen
	return builtValue{id: mapped.ID, typ: collectionType}, nil
}
