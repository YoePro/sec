package semantic

import (
	"fmt"
	"slices"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// activeBlockExpression is one block expression whose body is being lowered:
// its result edges branch to merge with one argument of resultType.
type activeBlockExpression struct {
	id         BlockExpressionID
	open       lexer.Token
	merge      *Block
	resultType TypeID
	edges      int
	// outer* are the temporaries of the enclosing expression, isolated while
	// the body is built; a test termination inside the body leaves the
	// whole invocation and ends them (testing.md § 21.1).
	outerTemporaries, outerPrepared, outerArm []pendingTemporary
}

// buildBlockExpression lowers a Sec 0.1.1 block expression as a local result
// continuation distinct from callable return and spawn completion: the body
// is an ordinary lexical scope lowered in place (an unsafe block keeps its
// lexical authorization provenance), every return that completes the block
// runs the cleanup of the scopes it leaves and then branches to the merge
// block with the result as its only argument, and the merge block parameter
// is the expression's value. A failure the body propagates through the block
// result (try, fallible assignment, residual handler failure) is a result
// edge as well (emitBlockFailureEdge), and a try-handler return completes the
// block like any other block return. The body's temporaries are isolated
// from the enclosing full expression, so a result edge never destroys an
// operand the continuation still owns. An owned result moves into the merge
// parameter (an owned local through own.move and cleanup.cancel before the
// block cleanup), which then has exactly one owner in the continuation.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(4)–(6)
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
//   - rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — § 8(3)–(4)
func (fb *functionBuilder) buildBlockExpression(expr *ast.BlockExpression, expected TypeID) (builtValue, error) {
	if expr.Body == nil {
		return builtValue{}, fb.unsupported("block expression without a body", expr.Token)
	}
	resultType := expected
	owned := false
	if typ, ok := fb.owner.analyzer.ResolvedTypeOf(expr); ok && typ.Kind != sema.InvalidType {
		owned = !fb.owner.triviallyDestructible(typ)
		interned, err := fb.owner.internType(typ)
		if err != nil {
			return builtValue{}, err
		}
		resultType = interned
	}
	if resultType == 0 {
		return builtValue{}, fb.unsupported("block expression without a resolved result type", expr.Token)
	}

	merge := fb.newBlock()
	ownership := OwnershipImmediate
	if owned {
		ownership = OwnershipOwned
	}
	parameter := fb.newValue(resultType, ownership, location(expr.Token))
	merge.Parameters = []Value{parameter}
	id := BlockExpressionID(len(fb.fn.BlockExpressions) + 1)
	record := BlockExpressionRecord{ID: id, MergeBlock: merge.ID, ResultType: resultType, Location: location(expr.Token)}
	if expr.Unsafe.Type != "" {
		marker := location(expr.Unsafe)
		record.Unsafe, record.UnsafeMarker = true, &marker
	}
	fb.fn.BlockExpressions = append(fb.fn.BlockExpressions, record)
	temporaries, prepared, armTemporaries, armDepth := fb.temporaries, fb.prepared, fb.armTemporaries, fb.armTemporaryDepth
	active := &activeBlockExpression{id: id, open: expr.Open, merge: merge, resultType: resultType,
		outerTemporaries: temporaries, outerPrepared: prepared, outerArm: armTemporaries}

	fb.temporaries, fb.prepared, fb.armTemporaries, fb.armTemporaryDepth = nil, nil, nil, 0
	unsafeScopes := fb.unsafeScopes
	if expr.Unsafe.Type != "" {
		fb.enterUnsafeScope(expr.Unsafe, expr.Body)
	}
	fb.blockExpressions = append(fb.blockExpressions, active)

	err := fb.buildScope(expr.Body)

	fb.blockExpressions = fb.blockExpressions[:len(fb.blockExpressions)-1]
	fb.unsafeScopes = unsafeScopes
	fb.temporaries, fb.prepared, fb.armTemporaries, fb.armTemporaryDepth = temporaries, prepared, armTemporaries, armDepth
	if err != nil {
		return builtValue{}, err
	}
	if fb.current != nil {
		// Sema rejects a reachable end; a lowered one would be a continuing
		// edge without a result (correction § 8(3)).
		return builtValue{}, fb.unsupported("block expression body whose end is reachable in Semantic IR", expr.Body.EndToken)
	}
	if active.edges == 0 {
		return builtValue{}, fb.unsupported("block expression without a result edge", expr.Token)
	}
	fb.current = merge
	return builtValue{id: parameter.ID, typ: resultType}, nil
}

// buildBlockResultReturn lowers a return that completes its block
// expression: the result is evaluated, the return's own temporaries and the
// left scopes are cleaned, and only then the result edge branches to the
// block's merge block (correction § 8(4)).
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(4), (6)
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
func (fb *functionBuilder) buildBlockResultReturn(stmt *ast.ReturnStatement) error {
	var target *activeBlockExpression
	for index := len(fb.blockExpressions) - 1; index >= 0; index-- {
		candidate := fb.blockExpressions[index]
		if candidate.open.File == stmt.BlockTarget.File && candidate.open.Line == stmt.BlockTarget.Line && candidate.open.Column == stmt.BlockTarget.Column {
			target = candidate
			break
		}
	}
	if target == nil {
		return fb.unsupported("local block-expression return outside its lowered block", stmt.Token)
	}
	if stmt.Value == nil {
		return fb.unsupported("block-expression return without a value", stmt.Token)
	}
	value, err := fb.buildExpr(stmt.Value, target.resultType)
	if err != nil {
		return err
	}
	if err := fb.destroyTemporaries(fb.prepared); err != nil {
		return err
	}
	fb.prepared = nil
	if err := fb.endFullExpression(); err != nil {
		return err
	}
	if fb.current == nil {
		return nil
	}
	// Every arm temporary in the body belongs to the block, which this edge
	// leaves completely; the scope exit itself continues like a fallthrough.
	if leaving, ok := fb.scopeCleanupExit(sema.CleanupExitBlockResult, stmt.Token); ok || len(fb.armTemporaries) != 0 {
		if err := fb.leaveArmTemporaries(true, sema.CleanupExitFallthrough, leaving.Exited, stmt.Token); err != nil {
			return err
		}
	}
	fb.runScopeCleanup(sema.CleanupExitBlockResult, stmt.Token)
	fb.scopesCleaned = nil
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: target.merge.ID, Arguments: []ValueID{value.id}}}, BlockExpressionID: target.id, Location: location(stmt.Token)})
	target.edges++
	fb.current = nil
	return nil
}

// emitBlockFailureEdge lowers a failure propagation emitted inside a block
// expression body (a bodyless try, fallible assignment or residual handler
// failure whose channel Sema resolved to the block result) as a result edge:
// the edge's own temporaries end, the scopes the error-propagation exit
// leaves are cleaned, and the Err/None result branches to the merge block.
// Every return the body lowers is such a propagation, because each source
// return in the body completes the block through buildBlockResultReturn.
//
// Rules:
//   - rules/errors/errorhandling.md — § 12 amendment (block expressions)
//   - rules/foundations/grammar.md — § 67A(5)–(6)
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
func (fb *functionBuilder) emitBlockFailureEdge(op Operation) {
	target := fb.blockExpressions[len(fb.blockExpressions)-1]
	source := lexer.Token{File: op.Location.File, Line: op.Location.Line, Column: op.Location.Column}
	if fb.propagatingTry.Line != 0 {
		source = fb.propagatingTry
	}
	fail := func(what string) {
		if fb.temporaryError == nil {
			fb.temporaryError = fb.unsupported(what, source)
		}
		fb.current.Operations = append(fb.current.Operations, Operation{Kind: OpUnreachable, Synthesized: true, Reason: "unlowered-block-failure", Location: op.Location})
	}
	if len(op.Operands) != 1 {
		fail("block expression failure edge without exactly one result")
		return
	}
	if value, ok := fb.valueType(op.Operands[0]); !ok || value != target.resultType {
		fail("failure propagation whose channel type differs from the block expression result")
		return
	}
	// The block's temporaries are isolated from the enclosing expression,
	// so every pending one belongs to this edge (destruction.md § 8(7)).
	if err := fb.destroyTemporaries(fb.prepared); err != nil && fb.temporaryError == nil {
		fb.temporaryError = err
	}
	if err := fb.destroyTemporaries(fb.temporaries); err != nil && fb.temporaryError == nil {
		fb.temporaryError = err
	}
	if leaving, ok := fb.scopeCleanupExit(sema.CleanupExitErrorPropagation, source); ok || len(fb.armTemporaries) != 0 {
		if err := fb.leaveArmTemporaries(true, sema.CleanupExitErrorPropagation, leaving.Exited, source); err != nil && fb.temporaryError == nil {
			fb.temporaryError = err
		}
	}
	fb.runScopeCleanup(sema.CleanupExitErrorPropagation, source)
	fb.scopesCleaned = nil
	fb.current.Operations = append(fb.current.Operations, Operation{Kind: OpBranch,
		Successors:        []BranchTarget{{Block: target.merge.ID, Arguments: []ValueID{op.Operands[0]}}},
		BlockExpressionID: target.id, Location: op.Location})
	target.edges++
}

// cleanupExitSpelling is the cleanup.run-scope exit kind of a Sema exit: a
// block result leaves its scopes and continues in the enclosing expression,
// which the existing fallthrough scope exit expresses (no new dialect kind,
// correction § 8(3)).
func cleanupExitSpelling(kind sema.CleanupExitKind) string {
	if kind == sema.CleanupExitBlockResult {
		return string(sema.CleanupExitFallthrough)
	}
	return string(kind)
}

// verifyBlockExpressionRecords checks every block expression record against
// the edges that carry its identity: the merge block takes exactly one
// parameter of the result type; every edge into it is a result edge, an
// unconditional branch with exactly one argument of that type; at least one
// such edge exists; the cleanup before an edge does not destroy the result it
// transfers; and no callable return carries a block identity.
//
// Rules:
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
//   - rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — § 8(3)–(4) (B56, B57, B58)
func verifyBlockExpressionRecords(fn *Function, blocks map[BlockID]*Block, values map[ValueID]Value) error {
	records := map[BlockExpressionID]BlockExpressionRecord{}
	merges := map[BlockID]BlockExpressionID{}
	for index, record := range fn.BlockExpressions {
		if record.ID != BlockExpressionID(index+1) {
			return fmt.Errorf("invalid block expression record @%d", record.ID)
		}
		merge := blocks[record.MergeBlock]
		if merge == nil {
			return fmt.Errorf("block expression @%d merge block ^%d is missing", record.ID, record.MergeBlock)
		}
		if len(merge.Parameters) != 1 || merge.Parameters[0].Type != record.ResultType {
			return fmt.Errorf("block expression @%d merge block ^%d must take exactly one result parameter of type !%d", record.ID, record.MergeBlock, record.ResultType)
		}
		if _, shared := merges[record.MergeBlock]; shared {
			return fmt.Errorf("block expression @%d shares merge block ^%d", record.ID, record.MergeBlock)
		}
		records[record.ID] = record
		merges[record.MergeBlock] = record.ID
	}
	for _, record := range fn.BlockExpressions {
		if record.Unsafe && !slices.ContainsFunc(fn.UnsafeScopes, func(scope UnsafeScope) bool {
			return record.UnsafeMarker != nil && scope.Marker == *record.UnsafeMarker && scope.contains(record.Location)
		}) {
			return fmt.Errorf("unsafe block expression @%d lost its lexical unsafe scope", record.ID)
		}
	}
	edges := map[BlockExpressionID]int{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.BlockExpressionID != 0 {
				record, known := records[op.BlockExpressionID]
				if !known {
					return fmt.Errorf("^%d %s references unknown block expression @%d", block.ID, op.Kind, op.BlockExpressionID)
				}
				if op.Kind != OpBranch {
					// B56: a local result never leaves as a callable return.
					return fmt.Errorf("^%d block expression @%d result edge lowered as %s instead of a local branch", block.ID, record.ID, op.Kind)
				}
				if len(op.Successors) != 1 || op.Successors[0].Block != record.MergeBlock {
					return fmt.Errorf("^%d block expression @%d result edge must branch only to its merge block ^%d", block.ID, record.ID, record.MergeBlock)
				}
				arguments := op.Successors[0].Arguments
				if len(arguments) != 1 {
					// B57: every continuing edge supplies one result.
					return fmt.Errorf("^%d block expression @%d result edge supplies %d results, want 1", block.ID, record.ID, len(arguments))
				}
				if value, ok := values[arguments[0]]; !ok || value.Type != record.ResultType {
					return fmt.Errorf("^%d block expression @%d result edge supplies an incompatible result", block.ID, record.ID)
				}
				// B58: the block cleanup before the edge must not end the
				// result it transfers.
				for _, earlier := range block.Operations {
					if earlier.Kind != OpOwnDestroyValue && earlier.Kind != OpDiscardValue && earlier.Kind != OpOwnDiscard {
						continue
					}
					for _, operand := range earlier.Operands {
						if operand == arguments[0] {
							return fmt.Errorf("^%d block expression @%d result is destroyed by %s before its result edge", block.ID, record.ID, earlier.Kind)
						}
					}
				}
				edges[record.ID]++
				continue
			}
			for _, successor := range op.Successors {
				if id, isMerge := merges[successor.Block]; isMerge {
					return fmt.Errorf("^%d %s enters block expression @%d merge block ^%d without a result edge", block.ID, op.Kind, id, successor.Block)
				}
			}
		}
	}
	for _, record := range fn.BlockExpressions {
		if edges[record.ID] == 0 {
			return fmt.Errorf("block expression @%d has no result edge", record.ID)
		}
	}
	return nil
}

// valueType finds the type of a value the function under construction
// already defines (a parameter, block parameter or operation result).
// Rules: rules/compiler/semantic_ir.md — "Amendment block expressions".
func (fb *functionBuilder) valueType(id ValueID) (TypeID, bool) {
	for _, parameter := range fb.fn.Parameters {
		if parameter.Value.ID == id {
			return parameter.Value.Type, true
		}
	}
	for _, block := range fb.fn.Blocks {
		for _, parameter := range block.Parameters {
			if parameter.ID == id {
				return parameter.Type, true
			}
		}
		for _, op := range block.Operations {
			for _, result := range op.Results {
				if result.ID == id {
					return result.Type, true
				}
			}
		}
	}
	return 0, false
}
