package semantic

import (
	"fmt"
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// MatchInitializationCFG records the initialization test before a source arm's
// variant test. ValueBlock is absent for `empty`; catch-all needs neither test
// nor value. The subject remains one canonical storage Place, never a fabricated
// union value representing empty.
// Rules: rules/control-flow/flowcontrol_match.md §§3–4,11; semantic_ir.md §§23,69.
type MatchInitializationCFG struct {
	TestBlock  BlockID
	ValueBlock BlockID
}

// emitEmptyAwareMatchPattern tests the single subject Place in source order.
// A variant reads it only after proving it initialized, `empty` tests only its
// state, and `_` reaches its one guard/body from either state. Guard-false edges
// resume the ordinary next source arm, without duplicated guards or cleanup.
// Rules: rules/control-flow/flowcontrol_match.md §§3–4,11,17,34;
// rules/compiler/semantic_ir.md §§23,69–70.
func (fb *functionBuilder) emitEmptyAwareMatchPattern(expr *ast.MatchExpression, plan sema.ResolvedMatchPlan, arm sema.ResolvedMatchArm, storage StorageID, matched, next *Block, boolType TypeID, matchID MatchID, token lexer.Token) (builtValue, *matchSubjectPlace, bool, *MatchInitializationCFG, error) {
	typ, err := fb.owner.internType(plan.SubjectType)
	if err != nil {
		return builtValue{}, nil, false, nil, err
	}
	subject := builtValue{typ: typ}
	if arm.PatternKind == sema.MatchPatternCatchAll {
		return subject, nil, false, nil, fb.emitMatchPattern(subject, plan, arm, matched, next, boolType, matchID, token)
	}
	if next == nil {
		return builtValue{}, nil, false, nil, fmt.Errorf("empty-aware pattern lacks its next source arm")
	}
	initialization := &MatchInitializationCFG{TestBlock: fb.current.ID}
	test := fb.result(Operation{Kind: OpStorageIsEmpty, Storage: storage, Location: location(token)}, boolType)
	trueBlock, falseBlock := matched, next
	var valueBlock *Block
	if arm.PatternKind != sema.MatchPatternEmptyState {
		valueBlock = fb.newBlock()
		initialization.ValueBlock = valueBlock.ID
		trueBlock, falseBlock = next, valueBlock
	}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{test.id}, Successors: []BranchTarget{{Block: trueBlock.ID}, {Block: falseBlock.ID}}, MatchID: matchID, MatchArmIndex: arm.SourceIndex, MatchStage: "pattern", MatchPatternKind: string(arm.PatternKind), Location: location(token)})
	if valueBlock == nil {
		return subject, nil, false, initialization, nil
	}
	fb.current = valueBlock
	var subjectPlace *matchSubjectPlace
	observed := false
	if observation, place, ok := fb.observeOwnedSubject(expr.Subject); ok {
		subject, subjectPlace, observed = observation, place, true
	} else {
		subject, err = fb.buildExpr(expr.Subject, 0)
		if err != nil {
			return builtValue{}, nil, false, nil, err
		}
	}
	err = fb.emitMatchPattern(subject, plan, arm, matched, next, boolType, matchID, token)
	return subject, subjectPlace, observed, initialization, err
}

// emptyStoragePredicate follows bool.not to the canonical storage-state test.
// A negated `is empty` proof must refine the opposite successor, not leave a
// valid initialized branch looking potentially empty to the read verifier.
// Rules: rules/declarations/unions.md §§8,10; semantic_ir.md §23;
// rules/foundations/operators.md — logical negation.
func emptyStoragePredicate(id ValueID, definitions map[ValueID]Operation) (StorageID, bool, ValueID, bool) {
	positive := true
	seen := map[ValueID]bool{}
	for !seen[id] {
		seen[id] = true
		op := definitions[id]
		if op.Kind == OpStorageIsEmpty {
			return op.Storage, positive, id, true
		}
		if op.Kind != OpBoolNot || len(op.Operands) != 1 {
			return 0, false, 0, false
		}
		id, positive = op.Operands[0], !positive
	}
	return 0, false, 0, false
}

// freshEmptyStoragePredicate ensures a state proof describes current storage:
// only pure bool.not/constants may intervene before its branch. A saved test
// cannot refine a Place after a store, call or other state-changing operation.
// Rules: rules/control-flow/flowcontrol_match.md §§3,11; semantic_ir.md §23;
// rules/memory/ownership.md — flow-sensitive state proofs.
func freshEmptyStoragePredicate(block *Block, test ValueID) bool {
	fresh := false
	for _, op := range block.Operations[:len(block.Operations)-1] {
		if op.Kind == OpStorageIsEmpty && len(op.Results) == 1 && op.Results[0].ID == test {
			fresh = true
			continue
		}
		if fresh && op.Kind != OpConstBool && op.Kind != OpBoolNot {
			fresh = false
		}
	}
	return fresh
}
