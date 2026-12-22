package semantic

import (
	"fmt"
	"math/big"
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// markMatchArmTerminators records terminal arm exits without replacing provenance already owned by a nested match.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func (fb *functionBuilder) markMatchArmTerminators(blocks []*Block, arm sema.ResolvedMatchArm, matchID MatchID) {
	for _, block := range blocks {
		if block == nil || len(block.Operations) == 0 {
			continue
		}
		terminator := &block.Operations[len(block.Operations)-1]
		if terminator.MatchID != 0 || (terminator.Kind != OpReturn && terminator.Kind != OpUnreachable && terminator.Kind != OpArithmeticFailure && terminator.Kind != OpPanic) {
			continue
		}
		terminator.MatchID = matchID
		terminator.MatchArmIndex = arm.SourceIndex
		terminator.MatchStage = "body-exit"
		terminator.MatchPatternKind = string(arm.PatternKind)
	}
}

// emitMatchPattern emits a resolved pattern test on an initialized subject; initialization-state tests use the separate empty-aware chain.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func (fb *functionBuilder) emitMatchPattern(subject builtValue, plan sema.ResolvedMatchPlan, arm sema.ResolvedMatchArm, matchedBlock, nextBlock *Block, boolType TypeID, matchID MatchID, token lexer.Token) error {
	meta := Operation{
		MatchID: matchID, MatchArmIndex: arm.SourceIndex, MatchStage: "pattern",
		MatchPatternKind: string(arm.PatternKind), Location: location(token),
	}
	if arm.PatternKind == sema.MatchPatternCatchAll {
		meta.Kind = OpBranch
		meta.Successors = []BranchTarget{{Block: matchedBlock.ID}}
		fb.emit(meta)
		return nil
	}
	if arm.PatternKind == sema.MatchPatternEmptyState {
		// A value is never `empty`; the state was tested before the subject.
		if nextBlock == nil {
			return fmt.Errorf("empty match arm %d has no false successor", arm.SourceIndex)
		}
		meta.Kind = OpBranch
		meta.Successors = []BranchTarget{{Block: nextBlock.ID}}
		fb.emit(meta)
		return nil
	}
	if nextBlock == nil {
		return fmt.Errorf("non-catch-all match arm %d has no false successor", arm.SourceIndex)
	}
	if arm.PatternKind == sema.MatchPatternResultErrVariant {
		return fb.emitErrorVariantPattern(subject, plan, arm, matchedBlock, nextBlock, boolType, meta, token)
	}

	var condition builtValue
	switch plan.SubjectKind {
	case sema.MatchSubjectEnum:
		definition, ok := fb.owner.enumDefinition(subject.typ)
		if !ok || arm.EnumNumericValue == nil && definition.RepresentationKind != EnumRepresentationString {
			return fb.unsupported("unresolved enum match pattern", token)
		}
		caseID, ok := enumCaseIDByName(definition, arm.EnumCaseName)
		if !ok {
			return fb.unsupported("unresolved enum match case", token)
		}
		constant := fb.result(Operation{
			Kind: OpEnumConstant, EnumCase: caseID, MatchID: matchID,
			MatchArmIndex: arm.SourceIndex, MatchStage: "pattern",
			MatchPatternKind: string(arm.PatternKind), Location: location(token),
		}, subject.typ)
		condition = fb.result(Operation{
			Kind: OpEnumCompare, Operands: []ValueID{subject.id, constant.id},
			IntegerCompare: IntegerCompareEQ, MatchID: matchID,
			MatchArmIndex: arm.SourceIndex, MatchStage: "pattern",
			MatchPatternKind: string(arm.PatternKind), Location: location(token),
		}, boolType)
	case sema.MatchSubjectUnion, sema.MatchSubjectOption:
		definition, ok := fb.owner.unionDefinition(subject.typ)
		if !ok || int(arm.UnionVariantIndex) >= len(definition.Variants) {
			return fb.unsupported("unresolved union match variant", token)
		}
		condition = fb.result(Operation{
			Kind: OpUnionIsVariant, Operands: []ValueID{subject.id},
			UnionVariant: UnionVariantIndex(arm.UnionVariantIndex), MatchID: matchID,
			MatchArmIndex: arm.SourceIndex, MatchStage: "pattern",
			MatchPatternKind: string(arm.PatternKind), Location: location(token),
		}, boolType)
		fb.variantGuard = condition.id
	case sema.MatchSubjectResult:
		condition = fb.result(Operation{
			Kind: OpResultIsErr, Operands: []ValueID{subject.id}, MatchID: matchID,
			MatchArmIndex: arm.SourceIndex, MatchStage: "pattern",
			MatchPatternKind: string(arm.PatternKind), Location: location(token),
		}, boolType)
		fb.variantGuard = condition.id
	default:
		return fb.unsupported("match subject kind "+string(plan.SubjectKind), token)
	}

	meta.Kind = OpCondBranch
	meta.Operands = []ValueID{condition.id}
	if plan.SubjectKind == sema.MatchSubjectResult && arm.PatternKind == sema.MatchPatternResultOk {
		// result.is-err is false for an Ok pattern.
		meta.Successors = []BranchTarget{{Block: nextBlock.ID}, {Block: matchedBlock.ID}}
	} else {
		meta.Successors = []BranchTarget{{Block: matchedBlock.ID}, {Block: nextBlock.ID}}
	}
	fb.emit(meta)
	return nil
}

// projectMatchPayload projects the selected arm payload with its resolved copy or ownership-transfer action.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func (fb *functionBuilder) projectMatchPayload(subject builtValue, arm sema.ResolvedMatchArm, matchID MatchID, token lexer.Token) (builtValue, bool, error) {
	action := UnionPayloadCopyTrivial
	switch arm.BindingAction {
	case sema.MatchBindingNone, sema.MatchBindingDiscard:
		return builtValue{}, false, nil
	case sema.MatchBindingCopyTrivial:
		// Package 12 deliberately supports only payload copies that need no
		// ownership commit or cleanup when a later guard rejects the arm.
	case sema.MatchBindingMove:
		if !fb.owner.lowersOwnership() {
			return builtValue{}, false, fb.unsupported("ownership-sensitive match payload binding "+string(arm.BindingAction), token)
		}
		action = UnionPayloadMove
	default:
		return builtValue{}, false, fb.unsupported("ownership-sensitive match payload binding "+string(arm.BindingAction), token)
	}

	meta := Operation{
		Operands: []ValueID{subject.id}, MatchID: matchID, MatchArmIndex: arm.SourceIndex,
		MatchStage: "pattern", MatchPatternKind: string(arm.PatternKind), Location: location(token),
	}
	switch arm.PatternKind {
	case sema.MatchPatternUnionVariant, sema.MatchPatternOptionSome, sema.MatchPatternResultErrVariant:
		container, variantIndex := subject, UnionVariantIndex(arm.UnionVariantIndex)
		if arm.PatternKind == sema.MatchPatternResultErrVariant {
			if !fb.errorArm.union {
				return builtValue{}, false, fb.unsupported("concrete error variant payload without a union error", token)
			}
			container, variantIndex = fb.errorArm.value, fb.errorArm.variant
		}
		value, err := fb.unionVariantPayload(container, variantIndex, arm.BindingType, action, meta, token)
		if err != nil {
			return builtValue{}, false, err
		}
		return value, true, nil
	case sema.MatchPatternResultOk, sema.MatchPatternResultErr:
		bindingType, err := fb.owner.internType(arm.BindingType)
		if err != nil {
			return builtValue{}, false, err
		}
		result, ok := fb.owner.module.Types.Lookup(subject.typ)
		if !ok || result.Kind != TypeResult {
			return builtValue{}, false, fb.unsupported("Result match payload without Result subject", token)
		}
		expected := result.Success
		meta.Kind = OpResultUnwrapOk
		if arm.PatternKind == sema.MatchPatternResultErr {
			expected = result.Error
			meta.Kind = OpResultUnwrapErr
		}
		if expected != bindingType {
			return builtValue{}, false, fb.unsupported("mismatched Result match payload", token)
		}
	default:
		return builtValue{}, false, fb.unsupported("payload binding for "+string(arm.PatternKind), token)
	}
	bindingType, err := fb.owner.internType(arm.BindingType)
	if err != nil {
		return builtValue{}, false, err
	}
	return fb.result(meta, bindingType), true, nil
}

// matchArmBindingIdentifier locates the source identifier used to query the canonical payload binding identity.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func matchArmBindingIdentifier(pattern ast.Expression) *ast.Identifier {
	unwrap := func(expression ast.Expression) ast.Expression {
		if reference, ok := expression.(*ast.RefExpression); ok {
			return reference.Value
		}
		return expression
	}
	switch pattern := pattern.(type) {
	case *ast.CallExpression:
		if len(pattern.Arguments) == 1 {
			identifier, _ := unwrap(pattern.Arguments[0]).(*ast.Identifier)
			return identifier
		}
	case *ast.OkExpression:
		identifier, _ := unwrap(pattern.Value).(*ast.Identifier)
		return identifier
	case *ast.ErrExpression:
		identifier, _ := unwrap(pattern.Value).(*ast.Identifier)
		return identifier
	case *ast.Identifier:
		return pattern
	}
	return nil
}

// bindMatchArm installs a payload binding for one arm and returns restoration of its previous lexical mapping.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func (fb *functionBuilder) bindMatchArm(arm *ast.MatchArm, plan sema.ResolvedMatchArm, value builtValue, hasValue bool) (func(), error) {
	fb.armPayloadBindings = nil
	if plan.BindingName == "" || plan.BindingName == "_" {
		return func() {}, nil
	}
	if !hasValue {
		return nil, fmt.Errorf("match binding %s has no projected payload", plan.BindingName)
	}
	identifier := matchArmBindingIdentifier(arm.Pattern.Expression())
	// `Err(E.Variant(binding))` keeps its binding in the error payload pattern
	// (MD-029).
	if payload := arm.Pattern.ErrorPayload; payload != nil && payload.Binding != nil {
		identifier = payload.Binding.Name
	}
	if identifier == nil || identifier.Value == "_" {
		return nil, fmt.Errorf("match binding %s has no source identifier", plan.BindingName)
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(identifier)
	if !ok {
		return nil, fmt.Errorf("match binding %s has no resolved identity", identifier.Value)
	}
	previous, existed := fb.bindings[fact.ID]
	fb.bindings[fact.ID] = binding{value: value.id, typ: value.typ}
	fb.armPayloadBindings = []sema.BindingID{fact.ID}
	return func() {
		if existed {
			fb.bindings[fact.ID] = previous
		} else {
			delete(fb.bindings, fact.ID)
		}
	}, nil
}

// rebindMatchArm points an arm's binding at the payload it took after its guard,
// in place of the guard's candidate.
// rebindMatchArm replaces the prospective guard binding with the payload owned after guard-success commit.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func (fb *functionBuilder) rebindMatchArm(armPlan sema.ResolvedMatchArm, value builtValue) error {
	if len(fb.armPayloadBindings) != 1 {
		return fmt.Errorf("guarded match binding %s has no resolved identity", armPlan.BindingName)
	}
	fb.bindings[fb.armPayloadBindings[0]] = binding{value: value.id, typ: value.typ}
	return nil
}

// blockIDOrZero encodes an absent optional CFG block without dereferencing it.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func blockIDOrZero(block *Block, present bool) BlockID {
	if !present || block == nil {
		return 0
	}
	return block.ID
}

// cloneBigInt detaches a resolved pattern constant so IR metadata cannot mutate Sema facts.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func cloneBigInt(value *big.Int) *big.Int {
	if value == nil {
		return nil
	}
	return new(big.Int).Set(value)
}
