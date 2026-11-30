package semantic

import "sec/internal/ast"

// buildNumericUnitProperty materializes Sema's constant through the existing
// static string and Option operations. No numeric owner representation or
// runtime allocation is needed, and no unit identity is reconstructed here.
// Rules: rules/library/core-library.md — §9.4(7);
// rules/corrections/applied/md150-float-core-members-correction-20261125-20261128.md — §8(3–6).
func (fb *functionBuilder) buildNumericUnitProperty(expr *ast.MemberExpression, typeID TypeID) (builtValue, error) {
	value, known := fb.owner.analyzer.NumericUnitConstantOf(expr)
	if !known || value.Aggregate == nil {
		return builtValue{}, fb.unsupported("numeric Unit without resolved constant", expr.Property.Token)
	}
	some, none, ok := fb.optionVariants(typeID)
	if !ok || fb.owner.maxPackage < 11 {
		return builtValue{}, fb.unsupported("numeric Unit without Option representation", expr.Property.Token)
	}
	op := Operation{Kind: OpUnionConstruct, UnionVariant: none, Location: locationFromExpression(expr)}
	if value.Aggregate.Variant == "Some" {
		definition, _ := fb.owner.unionDefinition(typeID)
		var payloadType TypeID
		for _, variant := range definition.Variants {
			if variant.Index == some {
				payloadType = variant.Payload
			}
		}
		payload := fb.result(Operation{Kind: OpConstString, String: value.Aggregate.Payload.String, Location: op.Location}, payloadType)
		op.UnionVariant = some
		op.Operands = []ValueID{payload.id}
		op.PayloadActions = []UnionPayloadAction{UnionPayloadCopyTrivial}
	}
	return fb.result(op, typeID), nil
}
