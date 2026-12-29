package semantic

import "sec/internal/sema"

// buildForeignUnionLiteral builds a C union from the one member its literal
// writes, already evaluated in explicit by source position.
// Rules: rules/platform/ffi.md — § 18; rules/compiler/semantic_ir.md — § 23(5).
func (fb *functionBuilder) buildForeignUnionLiteral(plan sema.ResolvedStructLiteralPlan, explicit map[int]builtValue, resultType TypeID, loc Location) (builtValue, error) {
	for index, field := range plan.FinalFields {
		if field.SourceKind != sema.StructFieldSourceExplicit {
			continue
		}
		return fb.result(Operation{Kind: OpForeignUnionConstruct, Location: loc, StructField: StructFieldID(index),
			Operands: []ValueID{explicit[field.SourceEntryIndex].id}}, resultType), nil
	}
	return builtValue{}, fb.unsupported("a C union literal without a member", plan.StructType.DeclarationToken)
}
