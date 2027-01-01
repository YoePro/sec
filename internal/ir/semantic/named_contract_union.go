package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// buildAggregateContractConversion lowers a conversion into a constrained
// struct or union. Both are types of their own in Semantic IR, not a named type
// over their carrier, so each membership contract is an ordinary comparison and
// the value takes its new name only where all of them passed.
// Rules: rules/types/contracts.md — §§ 5(3)–(4), 7(5), 12, 13.1; rules/declarations/unions.md — § 14.
func (fb *functionBuilder) buildAggregateContractConversion(call *ast.CallExpression, plan sema.ResolvedNamedContractConversion, target TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	source, err := fb.owner.internType(plan.SourceType)
	if err != nil {
		return builtValue{}, err
	}
	value, err := fb.buildExpr(call.Arguments[0], source)
	if err != nil {
		return builtValue{}, err
	}
	if err := fb.checkAggregateContracts(call, plan, value, point, protected); err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(call.Token)}, target), nil
}
