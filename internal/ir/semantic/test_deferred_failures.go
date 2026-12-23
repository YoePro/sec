package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// An invocation whose defers record test failures decides its outcome after
// its own cleanup. Its body is a function that receives the failure state by
// `ref mut` and returns only the requested outcome; its caller owns the state
// and publishes Failed when the call left it set. The caller is the parent
// invocation for a subtest and the test entry for a top-level test body.

// testStateIdentity offsets the identities of the compiler-owned failure
// state, which no source declaration or borrow has, from Sema's.
const testStateIdentity = 1 << 30

// defersTestingOperations reports a testing operation in a defer of this
// invocation's own body; a testing.Run body is another invocation.
// Rules: rules/tooling/testing.md — §§ 21.5(7)-(11), 22.4.
func (b *builder) defersTestingOperations(body *ast.BlockStatement) bool {
	found := false
	nested := map[*ast.CallExpression]bool{}
	_ = walk.Inspect(body, func(node any) error {
		if lambda, ok := node.(*ast.LambdaExpression); ok && b.analyzer.IsSubtestBody(lambda) {
			_ = walk.Inspect(lambda.Body, func(inner any) error {
				if call, ok := inner.(*ast.CallExpression); ok {
					nested[call] = true
				}
				return nil
			})
		}
		return nil
	})
	_ = walk.Inspect(body, func(node any) error {
		stmt, ok := node.(*ast.DeferStatement)
		if !ok {
			return nil
		}
		return walk.Inspect(stmt.Body, func(inner any) error {
			if call, ok := inner.(*ast.CallExpression); ok && !nested[call] {
				if _, testing := b.analyzer.ResolvedTestingOperationOf(call); testing {
					found = true
				}
			}
			return nil
		})
	})
	return found
}

// testStateReference is the caller-owned borrow of an invocation's failure
// state; it lives exactly as long as the synchronous call that receives it.
// Rules: rules/tooling/testing.md — §§ 21.5(8)-(11), 22.5;
// rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 31, 59.
func testStateReference(provenance sema.ReferenceProvenanceKind, proof string) *ReferenceMetadata {
	return &ReferenceMetadata{Borrow: testStateIdentity, Lifetime: testStateIdentity, Validity: ReferenceProven,
		ProofProvenance: proof, AddressSpace: AddressSpaceOrdinary,
		AddressStability: string(sema.AddressStabilityStable), Provenance: string(provenance)}
}

// receiveTestState declares the failure state an invocation body receives
// from its caller.
// Rules: rules/tooling/testing.md — § 21.5(8).
func (fb *functionBuilder) receiveTestState(boolType TypeID, loc Location) *ValueID {
	referenceType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: boolType, Mutable: true})
	value := fb.newValue(referenceType, OwnershipMutableReference, loc)
	metadata := testStateReference(sema.ReferenceProvenanceParameter, "caller-owned-borrow")
	fb.fn.Parameters = append(fb.fn.Parameters, Parameter{Name: "$test.failed", Value: value, Location: loc, Reference: metadata})
	fb.recordReference(value.ID, metadata)
	return &value.ID
}

// testStatePlace is the Place of a received failure state.
// Rules: rules/tooling/testing.md — §§ 9.5, 21.5(8)-(9).
func (fb *functionBuilder) testStatePlace(loc Location) builtValue {
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fb.test.boolType, Mutable: true})
	return fb.placeResult(Operation{Kind: OpReferenceDerefPlace, Operands: []ValueID{*fb.test.received},
		Reference: cloneReferenceMetadata(fb.references[*fb.test.received]), Location: loc}, placeType)
}

// declareTestState gives the caller the failure state of the invocation it is
// about to call, unset, and returns the reference to pass.
// Rules: rules/tooling/testing.md — §§ 9.5, 21.5(8), 22.4.
func (fb *functionBuilder) declareTestState(boolType TypeID, loc Location) (StorageID, builtValue) {
	id := fb.nextStorage
	fb.nextStorage++
	fb.fn.Storages = append(fb.fn.Storages, Storage{ID: id, Name: "$invocation.failed", Type: boolType, Mutable: true, AddressTaken: true, Class: StorageLocalAutomatic, Location: loc})
	unset := false
	initial := fb.result(Operation{Kind: OpConstBool, Bool: &unset, Location: loc}, boolType)
	fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: loc})
	fb.emit(Operation{Kind: OpStorageInit, Storage: id, Operands: []ValueID{initial.id}, Location: loc})
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: boolType, Mutable: true})
	identity := testStateIdentity + uint32(id)
	place := fb.placeResult(Operation{Kind: OpPlaceStorageRoot, Storage: id,
		Place: &PlaceMetadata{Root: identity, RootKind: PlaceRootLocal, Storage: identity, AddressSpace: AddressSpaceOrdinary}, Location: loc}, placeType)
	referenceType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: boolType, Mutable: true})
	value := fb.newValue(referenceType, OwnershipMutableReference, loc)
	metadata := testStateReference(sema.ReferenceProvenanceLocal, "lexical-borrow")
	metadata.OriginStorages = []uint32{identity}
	fb.emit(Operation{Kind: OpReferenceBorrowMutable, Operands: []ValueID{place.id}, Results: []Value{value}, Reference: metadata, Location: loc})
	fb.recordReference(value.ID, metadata)
	return id, builtValue{id: value.ID, typ: referenceType}
}

// completedOutcome is the outcome of an invocation whose call has returned:
// Failed when its body or its cleanup recorded a failure, otherwise the
// outcome the body requested.
// Rules: rules/tooling/testing.md — §§ 9.5, 21.5(9)-(11).
func (fb *functionBuilder) completedOutcome(state StorageID, requested builtValue, boolType TypeID, loc Location) builtValue {
	failed := fb.result(Operation{Kind: OpStorageLoad, Storage: state, Location: loc}, boolType)
	onFailure := fb.testOutcomeConstant(TestOutcomeFailed, loc)
	join := fb.newBlock()
	outcome := fb.newValue(fb.test.outcomeType, OwnershipImmediate, loc)
	join.Parameters = []Value{outcome}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.id}, Successors: []BranchTarget{
		{Block: join.ID, Arguments: []ValueID{onFailure.id}}, {Block: join.ID, Arguments: []ValueID{requested.id}},
	}, Location: loc})
	fb.current = join
	return builtValue{id: outcome.ID, typ: fb.test.outcomeType}
}

// buildDeferredTestEntry completes the entry of a test whose body decides its
// outcome after cleanup: the entry owns the failure state, calls the body and
// returns the completed outcome.
// Rules: rules/tooling/testing.md — §§ 21.5(9)-(10), 33.1–33.3.
func (fb *functionBuilder) buildDeferredTestEntry(entry *TestEntry, body *Function, boolType, outcomeType TypeID, loc Location) {
	block := fb.newBlock()
	fb.fn.Entry = block.ID
	fb.current = block
	fb.test = &testInvocation{entry: entry, boolType: boolType, outcomeType: outcomeType}
	state, reference := fb.declareTestState(boolType, loc)
	entry.FailureStorage = state
	requested := fb.result(Operation{Kind: OpDirectCall, Callee: body.ID, Operands: []ValueID{reference.id},
		ArgumentActions: []ArgumentAction{ArgumentMutableReference}, Location: loc}, outcomeType)
	outcome := fb.completedOutcome(state, requested, boolType, loc)
	fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{outcome.id}, Location: loc})
	fb.current = nil
}

// captureTestState passes a received failure state's Place into a defer body
// that records into this invocation, and returns how to leave the body.
// Rules: rules/tooling/testing.md — § 21.5(7)-(8); rules/control-flow/defer.md — §§ 9–11.
func (fb *functionBuilder) captureTestState(stmt *ast.DeferStatement, loc Location) (ValueID, Value, func(), bool) {
	if fb.test == nil || fb.test.received == nil || !fb.owner.defersTestingOperations(&ast.BlockStatement{Token: stmt.Token, Statements: []ast.Statement{stmt}}) {
		return 0, Value{}, nil, false
	}
	place := fb.testStatePlace(loc)
	parameter := fb.newValue(place.typ, OwnershipCompilerTemporary, loc)
	fb.test.captured = &parameter.ID
	return place.id, parameter, func() { fb.test.captured = nil }, true
}

// requireDeferredTestingOperation admits the operations a defer may record
// with; a terminal operation or a subtest never lowers there.
// Rules: rules/tooling/testing.md — § 21.5(2)-(8), (13).
func (fb *functionBuilder) requireDeferredTestingOperation(kind sema.TestingOperationKind, token lexer.Token) error {
	switch kind {
	case sema.TestingOperationExpect, sema.TestingOperationExpectEqual, sema.TestingOperationLog:
		if fb.test.captured != nil {
			return nil
		}
	}
	return fb.unsupported("testing."+string(kind)+" inside a test defer body", token)
}

// verifyReceivedTestState checks an invocation body that receives its failure
// state: a `ref mut bool` last parameter whose Places are only written with
// constant true, in the body and in the defers that capture them.
// Rules: rules/tooling/testing.md — §§ 9.5, 21.5(8)-(9).
func verifyReceivedTestState(module *Module, fn *Function) error {
	if len(fn.Parameters) == 0 || fn.Parameters[len(fn.Parameters)-1].Value.ID != fn.Subtest.FailureReference {
		return fmt.Errorf("invocation body without its failure state parameter")
	}
	state, ok := module.Types.Lookup(fn.Parameters[len(fn.Parameters)-1].Value.Type)
	if !ok || state.Kind != TypeReference || !state.Mutable || !typeHasKind(module.Types, state.Element, TypeBool) {
		return fmt.Errorf("invocation failure state must be a ref mut bool")
	}
	places := map[ValueID]bool{}
	truths := map[ValueID]bool{}
	return visitTestOperations(fn.Blocks, func(op Operation, _ bool) error {
		switch op.Kind {
		case OpConstBool:
			if len(op.Results) == 1 && op.Bool != nil && *op.Bool {
				truths[op.Results[0].ID] = true
			}
		case OpReferenceDerefPlace:
			if len(op.Operands) == 1 && op.Operands[0] == fn.Subtest.FailureReference && len(op.Results) == 1 {
				places[op.Results[0].ID] = true
			}
		case OpCleanupDeferRegister:
			if op.Region == nil {
				return nil
			}
			for _, block := range op.Region.Blocks {
				if block.ID != op.Region.Entry {
					continue
				}
				for index, operand := range op.Operands {
					if places[operand] && index < len(block.Parameters) {
						places[block.Parameters[index].ID] = true
					}
				}
			}
		case OpPlaceWrite:
			if len(op.Operands) == 2 && places[op.Operands[0]] && !truths[op.Operands[1]] {
				return fmt.Errorf("test failure state may only change to true")
			}
		}
		return nil
	})
}

// visitTestOperations visits every operation in block order, each defer region
// after the operation that registers it; deferred marks a region's operations.
// Rules: rules/compiler/semantic_ir.md — § 126.
func visitTestOperations(blocks []*Block, visit func(op Operation, deferred bool) error) error {
	var walkBlocks func(blocks []*Block, deferred bool) error
	walkBlocks = func(blocks []*Block, deferred bool) error {
		for _, block := range blocks {
			for _, op := range block.Operations {
				if err := visit(op, deferred); err != nil {
					return err
				}
				if op.Region != nil {
					if err := walkBlocks(op.Region.Blocks, true); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	return walkBlocks(blocks, false)
}
