package semantic

import (
	"fmt"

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
}

// buildBlockExpression lowers a Sec 0.1.1 block expression as a local result
// continuation distinct from callable return and spawn completion: the body
// is an ordinary lexical scope lowered in place (an unsafe block keeps its
// lexical authorization provenance), every return that completes the block
// runs the cleanup of the scopes it leaves and then branches to the merge
// block with the result as its only argument, and the merge block parameter
// is the expression's value. The body's temporaries are isolated from the
// enclosing full expression, so a result edge never destroys an operand the
// continuation still owns. Owned results and try propagation through the
// block result are named boundaries of this slice.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(4)–(6)
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
//   - rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — § 8(3)–(4)
func (fb *functionBuilder) buildBlockExpression(expr *ast.BlockExpression, expected TypeID) (builtValue, error) {
	if expr.Body == nil {
		return builtValue{}, fb.unsupported("block expression without a body", expr.Token)
	}
	if token, what, found := blockExpressionUnloweredTransfer(fb.owner.analyzer, expr); found {
		return builtValue{}, fb.unsupported(what, token)
	}
	resultType := expected
	if typ, ok := fb.owner.analyzer.ResolvedTypeOf(expr); ok && typ.Kind != sema.InvalidType {
		if !fb.owner.triviallyDestructible(typ) {
			return builtValue{}, fb.unsupported("block expression with an owned result", expr.Token)
		}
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
	parameter := fb.newValue(resultType, OwnershipImmediate, location(expr.Token))
	merge.Parameters = []Value{parameter}
	id := BlockExpressionID(len(fb.fn.BlockExpressions) + 1)
	fb.fn.BlockExpressions = append(fb.fn.BlockExpressions, BlockExpressionRecord{
		ID: id, MergeBlock: merge.ID, ResultType: resultType, Unsafe: expr.Unsafe.Type != "", Location: location(expr.Token),
	})
	active := &activeBlockExpression{id: id, open: expr.Open, merge: merge, resultType: resultType}

	temporaries, prepared, armTemporaries, armDepth := fb.temporaries, fb.prepared, fb.armTemporaries, fb.armTemporaryDepth
	fb.temporaries, fb.prepared, fb.armTemporaries, fb.armTemporaryDepth = nil, nil, nil, 0
	unsafeScopes := fb.unsafeScopes
	if expr.Unsafe.Type != "" {
		fb.unsafeScopes = append(append([]Location(nil), unsafeScopes...), location(expr.Unsafe))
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

// blockExpressionUnloweredTransfer finds a transfer in the block body whose
// lowering this slice does not provide: a try or fallible assignment that
// propagates through the block result, or a try handler whose return
// completes the block. Nested callables and nested block expressions own
// their transfers.
//
// Rules:
//   - rules/errors/errorhandling.md — § 12 amendment (block expressions)
//   - rules/compiler/semantic_ir.md — "Unsupported lowerings"
func blockExpressionUnloweredTransfer(analyzer *sema.Analyzer, expr *ast.BlockExpression) (lexer.Token, string, bool) {
	var token lexer.Token
	what := ""
	returnsToBlock := func(handlers []*ast.TryHandler) bool {
		found := false
		for _, handler := range handlers {
			ast.Visit(handler, func(node any) bool {
				switch node := node.(type) {
				case *ast.LambdaExpression, *ast.SpawnExpression, *ast.FunctionDeclaration:
					return false
				case *ast.ReturnStatement:
					if node.BlockTarget.Line == expr.Open.Line && node.BlockTarget.Column == expr.Open.Column && node.BlockTarget.File == expr.Open.File {
						found = true
					}
				}
				return !found
			})
		}
		return found
	}
	ast.Visit(expr.Body, func(node any) bool {
		if what != "" {
			return false
		}
		switch node := node.(type) {
		case *ast.LambdaExpression, *ast.SpawnExpression, *ast.FunctionDeclaration, *ast.BlockExpression:
			return false
		case *ast.TryExpression:
			if resolved, ok := analyzer.ResolvedTryOf(node); ok && tryPropagates(resolved.Kind) {
				token, what = node.Token, "try propagation through a block expression result"
			} else if plan, ok := analyzer.ResolvedTryPlanOf(node); ok && plan.ResidualPropagates {
				token, what = node.Token, "try propagation through a block expression result"
			} else if returnsToBlock(node.Handlers) {
				token, what = node.Token, "try handler return completing a block expression"
			}
		case *ast.TryAssignmentStatement:
			if resolved, ok := analyzer.ResolvedTryAssignmentOf(node); ok && resolved.Kind == sema.ResolvedTryAssignmentPropagation {
				token, what = node.Token, "fallible assignment propagation through a block expression result"
			} else if returnsToBlock(node.Handlers) {
				token, what = node.Token, "try handler return completing a block expression"
			}
		}
		return what == ""
	})
	return token, what, what != ""
}

// tryPropagates reports the resolved try kinds whose failure edge leaves
// through the enclosing result channel.
// Rules: rules/errors/errorhandling.md — § 12 "Propagation".
func tryPropagates(kind sema.ResolvedTryKind) bool {
	switch kind {
	case sema.ResolvedTryResultPropagation, sema.ResolvedTryResultReturnForwarding, sema.ResolvedTryArithmeticPropagation,
		sema.ResolvedTryBoundsPropagation, sema.ResolvedTryOptionPropagation, sema.ResolvedTryFailureSetPropagation:
		return true
	}
	return false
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
					if earlier.Kind != OpOwnDestroyValue && earlier.Kind != OpDiscardValue {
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
