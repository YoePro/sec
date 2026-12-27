package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// buildUnionContractConversion lowers a conversion into a constrained union
// without payloads. A named union is a union of its own in Semantic IR, not a
// named type over its carrier, so each membership contract is an ordinary test
// of the active variant and the value takes its new name only where all of
// them passed.
// Rules: rules/types/contracts.md — §§ 7(5), 12, 13.1; rules/declarations/unions.md — § 14.
func (fb *functionBuilder) buildUnionContractConversion(call *ast.CallExpression, plan sema.ResolvedNamedContractConversion, target TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	loc := location(call.Token)
	source, err := fb.owner.internType(plan.SourceType)
	if err != nil {
		return builtValue{}, err
	}
	value, err := fb.buildExpr(call.Arguments[0], source)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	for _, predicate := range plan.Predicates {
		passed := fb.newBlock()
		for _, variant := range predicate.Variants {
			holds := fb.result(Operation{Kind: OpUnionIsVariant, Operands: []ValueID{value.id}, UnionVariant: UnionVariantIndex(variant), Location: loc}, boolType)
			next := fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{holds.id}, Successors: []BranchTarget{{Block: passed.ID}, {Block: next.ID}}, Location: loc})
			fb.current = next
		}
		violation := fb.current
		fb.current = passed
		if err := fb.finishContractPredicate(call, predicate, violation, point, protected, loc); err != nil {
			return builtValue{}, err
		}
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, target), nil
}
