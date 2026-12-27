package semantic

import (
	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildExplicitArrayDefault constructs an explicit array default, whose
// elements each have their own value, in index order.
// Rules: rules/types/default_values.md — §§ 7, 28;
// rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 14, 24–27.
func (fb *functionBuilder) buildExplicitArrayDefault(typ sema.Type, resolution sema.DefaultResolution, typeID TypeID, loc Location, materializeArrays bool) (builtValue, error) {
	length, fixed := sema.FixedArrayLength(typ)
	if !fixed || !length.IsInt64() || length.Int64() != int64(len(resolution.Elements)) {
		return builtValue{}, fb.unsupported("incomplete fixed-array default for "+typ.Name, lexer.Token{File: loc.File, Line: loc.Line, Column: loc.Column})
	}
	elementType, err := fb.owner.internType(*typ.Element)
	if err != nil {
		return builtValue{}, err
	}
	op := Operation{Kind: OpArrayConstruct, ArrayElementType: elementType, ArrayLength: length.String(), Location: loc}
	for _, resolved := range resolution.Elements {
		element, err := fb.buildResolvedDefaultPlan(*typ.Element, resolved, loc, materializeArrays)
		if err != nil {
			return builtValue{}, err
		}
		fb.markDefaultOrigin(element.id, DefaultContextArrayElement, resolved.Kind)
		op.Operands = append(op.Operands, element.id)
		op.ArraySegmentKinds = append(op.ArraySegmentKinds, ArraySegmentElement)
		op.ArraySegmentLengths = append(op.ArraySegmentLengths, "1")
		op.ArrayActions = append(op.ArrayActions, ArrayActionConstructDirect)
	}
	return fb.result(op, typeID), nil
}
